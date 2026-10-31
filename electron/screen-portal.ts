/**
 * GNOME and KDE on Wayland: the screen and input through the desktop's
 * remote desktop portal, driven by screen-portal.py (python3 + GObject +
 * GStreamer, which those desktops ship). Someone at the computer allows it
 * the first time; the portal's restore token lets later sessions in
 * without asking.
 */

import { app, nativeImage } from 'electron';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import portalSource from './screen-portal.py?raw';
import type { RemoteInputArgs } from './tools/computerUseManager';
import type { IabFrame } from './tools/iabManager';
import { xdotoolKey } from './screen-linux';
import { encodeJpeg } from './workers/jpegEncoderClient';

const BTN_LEFT = 0x110;
const BTN_RIGHT = 0x111;
const BTN_MIDDLE = 0x112;
const FIRST_FRAME_WAIT_MS = 5_000;
/** The helper answers a shot at once; past this it is stuck. */
const SHOT_REPLY_MS = 5_000;
/** The name the helper registers with the portal: KDE titles its notice from <id>.desktop. */
const APP_ID = 'com.yetone.alma';
const LOG_MAX_BYTES = 1_000_000;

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

export interface RawFrame {
    format: string;
    width: number;
    height: number;
    stride: number;
}

/**
 * A raw BGRx/BGRA/RGBx/RGBA frame as tightly packed opaque BGRA, what
 * nativeImage.createFromBitmap takes; null for a format it can't be.
 */
export function toBgra(data: Buffer, f: RawFrame): Buffer | null {
    const swap = f.format.startsWith('RGB');
    if (!swap && !f.format.startsWith('BGR')) return null;
    const row = f.width * 4;
    if (f.stride < row || data.length < f.stride * f.height) return null;
    const out = Buffer.allocUnsafe(row * f.height);
    for (let y = 0; y < f.height; y++) {
        const src = y * f.stride;
        const dst = y * row;
        for (let x = 0; x < row; x += 4) {
            out[dst + x] = data[src + x + (swap ? 2 : 0)];
            out[dst + x + 1] = data[src + x + 1];
            out[dst + x + 2] = data[src + x + (swap ? 0 : 2)];
            out[dst + x + 3] = 255;
        }
    }
    return out;
}

/** Raw pixels to a JPEG no wider than maxWidth, encoded off the main thread when the worker is up. */
async function encodeRaw(data: Buffer, f: RawFrame, maxWidth: number, quality: number): Promise<IabFrame> {
    const bgra = toBgra(data, f);
    if (!bgra) throw new Error(`The screen stream sent pixels in ${f.format}, which Alma can't read`);
    let image = nativeImage.createFromBitmap(bgra, { width: f.width, height: f.height });
    if (f.width > maxWidth) image = image.resize({ width: maxWidth, quality: 'good' });
    const { width, height } = image.getSize();
    const q = Math.round(quality * 100);
    const jpeg = await encodeJpeg(image.toBitmap(), width, height, q).catch(() => image.toJPEG(q));
    return { data: jpeg.toString('base64'), width, height };
}

/**
 * Reads the helper's output: JSON lines, each "frame" line followed by its
 * bytes, which come in many chunks and are joined once.
 */
export function helperReader(onMessage: (msg: Record<string, unknown>, data?: Buffer) => void): (chunk: Buffer) => void {
    let chunks: Buffer[] = [];
    let gathered = 0;
    let frame: Record<string, unknown> | null = null;
    const need = () => (frame ? Number(frame.size) || 0 : 0);
    return chunk => {
        chunks.push(chunk);
        gathered += chunk.length;
        if (frame ? gathered < need() : !chunk.includes(10)) return;
        let buf = chunks.length === 1 ? chunks[0] : Buffer.concat(chunks);
        for (;;) {
            if (frame) {
                const size = need();
                if (buf.length < size) break;
                const header = frame;
                frame = null;
                const data = Buffer.from(buf.subarray(0, size));
                buf = buf.subarray(size);
                onMessage(header, data);
                continue;
            }
            const nl = buf.indexOf(10);
            if (nl < 0) break;
            const line = buf.subarray(0, nl).toString();
            buf = buf.subarray(nl + 1);
            let msg: Record<string, unknown>;
            try {
                msg = JSON.parse(line);
            } catch {
                continue;
            }
            if (msg.type === 'frame') frame = msg;
            else onMessage(msg);
        }
        chunks = buf.length ? [buf] : [];
        gathered = buf.length;
    };
}

/** The newest GStreamer warning or other helper complaint, without its log prefix. */
export function lastWarning(stderr: string): string {
    const lines = stderr
        .split('\n')
        .map(l => l.trim())
        .filter(Boolean);
    const line = lines.pop() ?? '';
    // "0:00:01.2 12345 0x55d WARN pipewiresrc gstpipewiresrc.c:123:fn:<src> message"
    const m = /\s(?:WARN|ERROR)\s+\S+\s+\S+?:\d+:[^:]*:(?:<[^>]*>)?\s*(.*)$/.exec(line);
    return (m ? m[1] : line).slice(0, 300);
}

/**
 * A hidden desktop entry under the id the helper registers, so KDE's
 * "is controlling the screen" notice says Alma rather than an unknown app.
 * A deb's own entry is alma.desktop and an AppImage may have none.
 */
function ensureDesktopEntry(): void {
    const dir = path.join(process.env.XDG_DATA_HOME || path.join(os.homedir(), '.local', 'share'), 'applications');
    const file = path.join(dir, `${APP_ID}.desktop`);
    const exec = process.env.APPIMAGE || process.execPath;
    const body = `[Desktop Entry]\nType=Application\nName=Alma\nExec="${exec}" %U\nIcon=alma\nNoDisplay=true\n`;
    try {
        if (fs.existsSync(file) && fs.readFileSync(file, 'utf8') === body) return;
        fs.mkdirSync(dir, { recursive: true });
        fs.writeFileSync(file, body);
    } catch (e) {
        console.warn('[screen-portal] Could not write the desktop entry:', e);
    }
}

/**
 * screen-sharing.log in the app's logs folder: the helper's stderr and how
 * each session ended. After an update restart Alma's own output goes to
 * /dev/null, and this was the only way to see why a stream had no picture.
 */
function openLog(): (line: string) => void {
    try {
        const dir = app.getPath('logs');
        const file = path.join(dir, 'screen-sharing.log');
        fs.mkdirSync(dir, { recursive: true });
        if (fs.existsSync(file) && fs.statSync(file).size > LOG_MAX_BYTES) fs.renameSync(file, `${file}.1`);
        const out = fs.createWriteStream(file, { flags: 'a' });
        out.on('error', () => {});
        out.write(`\n--- ${new Date().toISOString()} Alma ${app.getVersion()} ---\n`);
        return line => {
            if (out.writable) out.write(line.endsWith('\n') ? line : `${line}\n`);
        };
    } catch {
        return () => {};
    }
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
    // GStreamer's warnings on stderr say why a stream that started sends nothing.
    const env = { ...process.env, GST_DEBUG: process.env.GST_DEBUG ?? '2', GST_DEBUG_NO_COLOR: '1' };
    ensureDesktopEntry();
    const log = openLog();
    const child = spawn('python3', ['-I', '-c', portalSource, tokenFile, APP_ID], { stdio: ['pipe', 'pipe', 'pipe'], env });
    let latest: IabFrame | null = null;
    /** Answers to "shot", in order: a frame's header and bytes, or null for "same". */
    let shots: Array<(reply: { header: Record<string, unknown>; data: Buffer } | null) => void> = [];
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
            if (!failure) log(`failed: ${e.message}`);
            failure = e;
            reject(e);
            const pending = shots;
            shots = [];
            for (const res of pending) res(null);
        };
        child.on('error', e => fail((e as NodeJS.ErrnoException).code === 'ENOENT' ? new Error('Install python3 to stream this screen') : e));
        child.stderr.on('data', (b: Buffer) => {
            stderr = (stderr + b.toString()).slice(-2_000);
            log(b.toString());
        });
        child.on('exit', code => {
            log(`helper exited (${code ?? 'killed'})`);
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
                const deadline = Date.now() + FIRST_FRAME_WAIT_MS;
                for (;;) {
                    const reply = await new Promise<{ header: Record<string, unknown>; data: Buffer } | null>(res => {
                        shots.push(res);
                        send({ cmd: 'shot' });
                        setTimeout(() => {
                            if (!shots.includes(res)) return;
                            fail(new Error('The screen sharing helper stopped answering'));
                            close();
                        }, SHOT_REPLY_MS).unref();
                    });
                    if (failure) throw failure;
                    if (reply) {
                        const h = reply.header;
                        const raw: RawFrame = {
                            format: String(h.format),
                            width: Number(h.width) || 0,
                            height: Number(h.height) || 0,
                            stride: Number(h.stride) || 0,
                        };
                        latest =
                            raw.format === 'jpeg'
                                ? { data: reply.data.toString('base64'), width: raw.width, height: raw.height }
                                : await encodeRaw(reply.data, raw, maxWidth, quality);
                        return latest;
                    }
                    // A still screen sends nothing new: the last picture stands.
                    if (latest) return latest;
                    if (Date.now() > deadline) {
                        const why = lastWarning(stderr);
                        log(`no picture after ${FIRST_FRAME_WAIT_MS}ms`);
                        throw new Error(`The screen stream sent no picture${why ? `: ${why}` : ''}`);
                    }
                    await new Promise(r => setTimeout(r, 200));
                }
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

        child.stdout.on(
            'data',
            helperReader((msg, data) => {
                if (msg.type === 'frame' && data) shots.shift()?.({ header: msg, data });
                else if (msg.type === 'same') shots.shift()?.(null);
                else if (msg.type === 'status' && msg.state === 'asking') {
                    if (msg.restoring !== true) opts.onAsking?.();
                } else if (msg.type === 'status' && msg.state === 'ready') resolve(screen);
                else if (msg.type === 'error') fail(new Error(String(msg.message)));
            })
        );
    });
}
