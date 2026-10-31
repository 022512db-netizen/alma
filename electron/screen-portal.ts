/**
 * GNOME and KDE on Wayland: the screen and input through the desktop's
 * remote desktop portal, driven by screen-portal.py (python3 + GObject +
 * GStreamer, which those desktops ship). Someone at the computer allows it
 * the first time; the portal's restore token lets later sessions in
 * without asking.
 */

import { app } from 'electron';
import { spawn } from 'node:child_process';
import path from 'node:path';
import { createInterface } from 'node:readline';
import portalSource from './screen-portal.py?raw';
import type { RemoteInputArgs } from './tools/computerUseManager';
import type { IabFrame } from './tools/iabManager';
import { xdotoolKey } from './screen-linux';

const BTN_LEFT = 0x110;
const BTN_RIGHT = 0x111;
const BTN_MIDDLE = 0x112;
/** A still screen sends no new frames; after this long the last one stands. */
const FRESH_FRAME_WAIT_MS = 1_000;
const FIRST_FRAME_WAIT_MS = 5_000;

const KEYSYMS: Record<string, number> = {
    Return: 0xff0d,
    Tab: 0xff09,
    BackSpace: 0xff08,
    Delete: 0xffff,
    Escape: 0xff1b,
    Left: 0xff51,
    Up: 0xff52,
    Right: 0xff53,
    Down: 0xff54,
    Home: 0xff50,
    End: 0xff57,
    Page_Up: 0xff55,
    Page_Down: 0xff56,
    space: 0x20,
    minus: 0x2d,
    equal: 0x3d,
    bracketleft: 0x5b,
    bracketright: 0x5d,
    backslash: 0x5c,
    semicolon: 0x3b,
    apostrophe: 0x27,
    comma: 0x2c,
    period: 0x2e,
    slash: 0x2f,
    grave: 0x60,
    ctrl: 0xffe3,
    shift: 0xffe1,
    alt: 0xffe9,
    super: 0xffeb,
};

/** An X keysym name ("Left", "F5", "a") as its number. */
export function keysym(name: string): number | null {
    if (name in KEYSYMS) return KEYSYMS[name];
    const f = /^F(\d+)$/.exec(name);
    if (f) return 0xffbe + Number(f[1]) - 1;
    if (/^[a-z0-9]$/.test(name)) return name.charCodeAt(0);
    return null;
}

/** The keysym that types a character: Latin-1 as itself, the rest as Unicode keysyms. */
export function charKeysym(ch: string): number {
    if (ch === '\n') return KEYSYMS.Return;
    if (ch === '\t') return KEYSYMS.Tab;
    const cp = ch.codePointAt(0) ?? 0x20;
    return (cp >= 0x20 && cp <= 0x7e) || (cp >= 0xa0 && cp <= 0xff) ? cp : 0x01000000 + cp;
}

export interface PortalScreen {
    shot(args: { maxWidth: number; quality: number }): Promise<IabFrame>;
    input(args: RemoteInputArgs): Promise<void>;
    close(): void;
}

export interface PortalOptions {
    /** The portal is asking at the computer (no restore token yet, or it was revoked). */
    onAsking?: () => void;
    signal?: AbortSignal;
}

export function openPortalScreen(opts: PortalOptions = {}): Promise<PortalScreen> {
    const tokenFile = path.join(app.getPath('userData'), 'screen-portal-token');
    const child = spawn('python3', ['-I', '-c', portalSource, tokenFile], { stdio: ['pipe', 'pipe', 'pipe'] });
    let latest: IabFrame | null = null;
    let fresh = false;
    let waiters: Array<(f: IabFrame) => void> = [];
    let failure: Error | null = null;
    let config = '';
    let stderr = '';

    const send = (msg: Record<string, unknown>) => {
        if (child.stdin.writable) child.stdin.write(`${JSON.stringify(msg)}\n`);
    };
    const close = () => {
        child.stdin.end();
        setTimeout(() => child.kill(), 2_000).unref();
    };
    opts.signal?.addEventListener('abort', close, { once: true });

    return new Promise((resolve, reject) => {
        const fail = (e: Error) => {
            failure = e;
            reject(e);
        };
        child.on('error', e => fail((e as NodeJS.ErrnoException).code === 'ENOENT' ? new Error('Install python3 to stream this screen') : e));
        child.stderr.on('data', (b: Buffer) => {
            stderr = (stderr + b.toString()).slice(-2_000);
        });
        child.on('exit', code => {
            const why = /No module named 'gi'|Namespace Gst not available/.test(stderr)
                ? 'Install python3-gi and the GStreamer introspection data (gir1.2-gstreamer-1.0) to stream this screen'
                : `The screen sharing helper stopped (${code ?? 'killed'})${stderr ? `: ${stderr.trim().split('\n').pop()}` : ''}`;
            fail(failure ?? new Error(why));
        });

        const screen: PortalScreen = {
            async shot({ maxWidth, quality }) {
                if (failure) throw failure;
                const want = `${maxWidth}:${Math.round(quality * 100)}`;
                if (want !== config) {
                    config = want;
                    send({ cmd: 'config', max_width: maxWidth, quality: Math.round(quality * 100) });
                }
                if (fresh && latest) {
                    fresh = false;
                    return latest;
                }
                const frame = await new Promise<IabFrame | null>(res => {
                    const t = setTimeout(() => res(null), latest ? FRESH_FRAME_WAIT_MS : FIRST_FRAME_WAIT_MS);
                    waiters.push(f => {
                        clearTimeout(t);
                        res(f);
                    });
                });
                fresh = false;
                if (frame) return frame;
                if (latest) return latest;
                throw failure ?? new Error('The screen stream sent no picture');
            },
            async input(args) {
                if (failure) throw failure;
                switch (args.kind) {
                    case 'pointer': {
                        send({ cmd: 'motion', x: args.x, y: args.y });
                        const button = args.button === 'right' ? BTN_RIGHT : args.button === 'middle' ? BTN_MIDDLE : BTN_LEFT;
                        const press = (b: number) => {
                            send({ cmd: 'button', button: b, state: 1 });
                            send({ cmd: 'button', button: b, state: 0 });
                        };
                        if (args.action === 'down') send({ cmd: 'button', button, state: 1 });
                        else if (args.action === 'up') send({ cmd: 'button', button, state: 0 });
                        else if (args.action === 'click') press(button);
                        else if (args.action === 'double') {
                            press(BTN_LEFT);
                            await new Promise(r => setTimeout(r, 30));
                            press(BTN_LEFT);
                        } else if (args.action === 'right') press(BTN_RIGHT);
                        else if (args.action === 'middle') press(BTN_MIDDLE);
                        return;
                    }
                    case 'scroll':
                        send({ cmd: 'motion', x: args.x, y: args.y });
                        // Natural direction in, wheel direction out: positive dy shows what is above.
                        send({ cmd: 'axis', dx: -args.dx, dy: -args.dy });
                        return;
                    case 'key': {
                        const names = xdotoolKey(args.key)?.split('+');
                        const syms = names?.map(keysym);
                        if (!syms || syms.some(s => s === null)) throw new Error(`Unknown key: ${args.key}`);
                        for (const s of syms) send({ cmd: 'keysym', keysym: s, state: 1 });
                        for (const s of [...syms].reverse()) send({ cmd: 'keysym', keysym: s, state: 0 });
                        return;
                    }
                    case 'text':
                        for (const ch of args.text) {
                            const s = charKeysym(ch);
                            send({ cmd: 'keysym', keysym: s, state: 1 });
                            send({ cmd: 'keysym', keysym: s, state: 0 });
                        }
                        return;
                }
            },
            close,
        };

        createInterface({ input: child.stdout }).on('line', line => {
            let msg: Record<string, unknown>;
            try {
                msg = JSON.parse(line);
            } catch {
                return;
            }
            if (msg.type === 'frame' && typeof msg.data === 'string') {
                latest = { data: msg.data, width: Number(msg.width) || 0, height: Number(msg.height) || 0 };
                fresh = true;
                const ws = waiters;
                waiters = [];
                for (const w of ws) w(latest);
            } else if (msg.type === 'status' && msg.state === 'asking') {
                if (msg.restoring !== true) opts.onAsking?.();
            } else if (msg.type === 'status' && msg.state === 'ready') {
                resolve(screen);
            } else if (msg.type === 'error') {
                fail(new Error(String(msg.message)));
            }
        });
    });
}
