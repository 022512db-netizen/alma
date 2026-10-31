/**
 * The Linux side of `/ws/screen`: what the macOS helper does there, done
 * with what the desktop already has, the way a second mouse and keyboard
 * would.
 *
 *   X11:              desktopCapturer thumbnails (Chromium's own X11 grab)
 *                     and xdotool.
 *   wlroots Wayland:  grim (wlr-screencopy), wtype (virtual keyboard) and
 *   (Sway, Hyprland…) our own virtual pointer (wayland-pointer.ts).
 *
 *   GNOME, KDE:       the remote desktop portal (screen-portal.ts), which
 *                     asks at the computer once.
 */

import { desktopCapturer, screen } from 'electron';
import { execFile } from 'node:child_process';
import type { RemoteInputArgs } from './tools/computerUseManager';
import type { IabFrame } from './tools/iabManager';
import { openPortalScreen, type PortalOptions } from './screen-portal';
import { BTN_LEFT, BTN_MIDDLE, BTN_RIGHT, connectVirtualPointer, type VirtualPointer } from './wayland-pointer';

/** Wheel pixels per xdotool wheel click. */
const WHEEL_STEP_PX = 40;

export interface LinuxScreen {
    shot(args: { maxWidth: number; quality: number; displayId?: number }): Promise<IabFrame>;
    input(args: RemoteInputArgs): Promise<void>;
    close(): void;
}

/** This session's screen and input, or why there are none. */
export async function openLinuxScreen(opts: PortalOptions = {}): Promise<LinuxScreen | { problem: string }> {
    if (process.env.WAYLAND_DISPLAY) {
        let pointer: VirtualPointer | null = null;
        try {
            pointer = await connectVirtualPointer();
        } catch {
            // Not wlroots: GNOME, KDE and the like hand out the screen through the portal.
        }
        if (pointer) return waylandScreen(pointer);
        try {
            return await openPortalScreen(opts);
        } catch (e) {
            return { problem: e instanceof Error ? e.message : String(e) };
        }
    }
    if (!process.env.DISPLAY) return { problem: 'Screen streaming on Linux needs an X11 or Wayland display' };
    return { shot: shotLinuxDisplay, input: createLinuxInput(), close: () => undefined };
}

function display(displayId?: number) {
    const all = screen.getAllDisplays();
    const d = (displayId ? all.find(x => x.id === displayId) : undefined) ?? screen.getPrimaryDisplay();
    return { d, index: Math.max(0, all.indexOf(d)) };
}

export async function shotLinuxDisplay(args: { maxWidth: number; quality: number; displayId?: number }): Promise<IabFrame> {
    const { d, index } = display(args.displayId);
    const scale = d.scaleFactor || 1;
    const width = Math.min(args.maxWidth, Math.round(d.bounds.width * scale));
    const height = Math.round((width * d.bounds.height) / d.bounds.width);
    const sources = await desktopCapturer.getSources({ types: ['screen'], thumbnailSize: { width, height } });
    const source = sources.find(s => s.display_id === String(d.id)) ?? sources[index] ?? sources[0];
    if (!source || source.thumbnail.isEmpty()) throw new Error('No screen to capture');
    const size = source.thumbnail.getSize();
    const data = source.thumbnail.toJPEG(Math.round(args.quality * 100)).toString('base64');
    return { data, width: size.width, height: size.height };
}

const KEYSYMS: Record<string, string> = {
    return: 'Return',
    enter: 'Return',
    tab: 'Tab',
    delete: 'BackSpace',
    backspace: 'BackSpace',
    forwarddelete: 'Delete',
    escape: 'Escape',
    esc: 'Escape',
    left: 'Left',
    right: 'Right',
    up: 'Up',
    down: 'Down',
    home: 'Home',
    end: 'End',
    pageup: 'Page_Up',
    pagedown: 'Page_Down',
    space: 'space',
    '-': 'minus',
    '=': 'equal',
    '[': 'bracketleft',
    ']': 'bracketright',
    '\\': 'backslash',
    ';': 'semicolon',
    "'": 'apostrophe',
    ',': 'comma',
    '.': 'period',
    '/': 'slash',
    '`': 'grave',
};

/**
 * The helper's combo ("cmd+shift+left") as an xdotool key ("ctrl+shift+Left").
 * The phone and a Mac speak in ⌘ shortcuts, so ⌘ means what it does there:
 * ctrl for ⌘C/⌘V/⌘Z, alt for ⌘Tab, super for ⌘Space.
 */
export function xdotoolKey(combo: string): string | null {
    const parts = combo.split('+').map(p => p.trim().toLowerCase());
    const last = parts.pop();
    if (!last) return null;
    const key = KEYSYMS[last] ?? (/^f([1-9]|1[0-9]|2[0-4])$/.test(last) ? last.toUpperCase() : /^[a-z0-9]$/.test(last) ? last : null);
    if (!key) return null;
    const mods = new Set<string>();
    for (const m of parts) {
        if (m === 'cmd' || m === 'command' || m === 'meta') mods.add(key === 'Tab' ? 'alt' : key === 'space' ? 'super' : 'ctrl');
        else if (m === 'ctrl' || m === 'control') mods.add('ctrl');
        else if (m === 'opt' || m === 'option' || m === 'alt') mods.add('alt');
        else if (m === 'shift') mods.add('shift');
        else return null;
    }
    return [...mods, key].join('+');
}

function run(tool: string, args: string[], opts: { buffer?: boolean } = {}): Promise<Buffer> {
    return new Promise((resolve, reject) => {
        execFile(tool, args, { timeout: 5_000, encoding: 'buffer', maxBuffer: 64 * 1024 * 1024 }, (err, stdout) => {
            if (!err) return resolve(opts.buffer ? stdout : Buffer.alloc(0));
            if ((err as NodeJS.ErrnoException).code === 'ENOENT') {
                return reject(new Error(`Install ${tool} on this computer to stream and control it (e.g. sudo apt install ${tool})`));
            }
            reject(err);
        });
    });
}

const xdotool = (args: string[]) => run('xdotool', args).then(() => undefined);

export function createLinuxInput() {
    let wheelX = 0;
    let wheelY = 0;
    const at = (fx: number, fy: number, displayId?: number) => {
        const { d } = display(displayId);
        const scale = d.scaleFactor || 1;
        return [String(Math.round((d.bounds.x + fx * d.bounds.width) * scale)), String(Math.round((d.bounds.y + fy * d.bounds.height) * scale))];
    };
    const button = (b?: string) => (b === 'right' ? '3' : b === 'middle' ? '2' : '1');

    return async (args: RemoteInputArgs): Promise<void> => {
        switch (args.kind) {
            case 'pointer': {
                const move = ['mousemove', '--sync', ...at(args.x, args.y, args.display_id)];
                switch (args.action) {
                    case 'move':
                        return xdotool(move);
                    case 'down':
                        return xdotool([...move, 'mousedown', button(args.button)]);
                    case 'up':
                        return xdotool([...move, 'mouseup', button(args.button)]);
                    case 'click':
                        return xdotool([...move, 'click', button(args.button)]);
                    case 'double':
                        return xdotool([...move, 'click', '--repeat', '2', '--delay', '30', '1']);
                    case 'right':
                        return xdotool([...move, 'click', '3']);
                    case 'middle':
                        return xdotool([...move, 'click', '2']);
                }
                return;
            }
            case 'scroll': {
                // Natural direction, like the helper: positive dy shows what is above.
                wheelY += args.dy;
                wheelX += args.dx;
                const ny = Math.trunc(wheelY / WHEEL_STEP_PX);
                const nx = Math.trunc(wheelX / WHEEL_STEP_PX);
                wheelY -= ny * WHEEL_STEP_PX;
                wheelX -= nx * WHEEL_STEP_PX;
                if (!ny && !nx) return;
                const cmd = ['mousemove', ...at(args.x, args.y, args.display_id)];
                if (ny) cmd.push('click', '--repeat', String(Math.abs(ny)), '--delay', '0', ny > 0 ? '4' : '5');
                if (nx) cmd.push('click', '--repeat', String(Math.abs(nx)), '--delay', '0', nx > 0 ? '6' : '7');
                return xdotool(cmd);
            }
            case 'key': {
                const key = xdotoolKey(args.key);
                if (!key) throw new Error(`Unknown key: ${args.key}`);
                return xdotool(['key', '--clearmodifiers', key]);
            }
            case 'text':
                return xdotool(['type', '--clearmodifiers', '--delay', '0', '--', args.text]);
        }
    };
}

/** Width and height from a JPEG's start-of-frame. */
export function jpegSize(buf: Buffer): { width: number; height: number } | null {
    let i = 2;
    while (i + 9 < buf.length && buf[i] === 0xff) {
        const marker = buf[i + 1];
        if (marker >= 0xc0 && marker <= 0xcf && marker !== 0xc4 && marker !== 0xc8 && marker !== 0xcc) {
            return { height: buf.readUInt16BE(i + 5), width: buf.readUInt16BE(i + 7) };
        }
        i += 2 + buf.readUInt16BE(i + 2);
    }
    return null;
}

/** The helper's combo as wtype arguments: ["-M", "ctrl", "-k", "Left", "-m", "ctrl"]. */
export function wtypeKey(combo: string): string[] | null {
    const key = xdotoolKey(combo);
    if (!key) return null;
    const parts = key.split('+');
    const name = parts.pop() as string;
    const mods = parts.map(m => (m === 'super' ? 'logo' : m));
    return [...mods.flatMap(m => ['-M', m]), '-k', name, ...mods.flatMap(m => ['-m', m])];
}

function waylandScreen(first: VirtualPointer): LinuxScreen {
    let pointer: VirtualPointer | null = first;
    const ensure = async () => {
        if (!pointer || pointer.closed) pointer = await connectVirtualPointer();
        return pointer;
    };
    // The virtual pointer's absolute motion spans the whole output layout.
    const layout = () => {
        const all = screen.getAllDisplays().map(d => d.bounds);
        const x = Math.min(...all.map(b => b.x));
        const y = Math.min(...all.map(b => b.y));
        return { x, y, width: Math.max(...all.map(b => b.x + b.width)) - x, height: Math.max(...all.map(b => b.y + b.height)) - y };
    };
    const moveTo = async (fx: number, fy: number, displayId?: number) => {
        const p = await ensure();
        const { d } = display(displayId);
        const l = layout();
        p.move(d.bounds.x - l.x + fx * d.bounds.width, d.bounds.y - l.y + fy * d.bounds.height, l.width, l.height);
        return p;
    };
    const code = (b?: string) => (b === 'right' ? BTN_RIGHT : b === 'middle' ? BTN_MIDDLE : BTN_LEFT);
    const click = async (p: VirtualPointer, c: number, times = 1) => {
        for (let n = 0; n < times; n++) {
            if (n) await new Promise(r => setTimeout(r, 30));
            p.button(c, true);
            p.button(c, false);
        }
    };

    return {
        async shot({ maxWidth, quality, displayId }) {
            const { d } = display(displayId);
            const b = d.bounds;
            const s = Math.min(d.scaleFactor || 1, maxWidth / b.width);
            const jpeg = await run(
                'grim',
                ['-t', 'jpeg', '-q', String(Math.round(quality * 100)), '-s', s.toFixed(3), '-g', `${b.x},${b.y} ${b.width}x${b.height}`, '-'],
                { buffer: true }
            );
            const size = jpegSize(jpeg) ?? { width: Math.round(b.width * s), height: Math.round(b.height * s) };
            return { data: jpeg.toString('base64'), ...size };
        },
        async input(args) {
            switch (args.kind) {
                case 'pointer': {
                    const p = await moveTo(args.x, args.y, args.display_id);
                    switch (args.action) {
                        case 'down':
                            return p.button(code(args.button), true);
                        case 'up':
                            return p.button(code(args.button), false);
                        case 'click':
                            return click(p, code(args.button));
                        case 'double':
                            return click(p, BTN_LEFT, 2);
                        case 'right':
                            return click(p, BTN_RIGHT);
                        case 'middle':
                            return click(p, BTN_MIDDLE);
                    }
                    return;
                }
                case 'scroll': {
                    const p = await moveTo(args.x, args.y, args.display_id);
                    // Natural direction in, wheel direction out: positive dy shows what is above.
                    return p.scroll(-args.dx, -args.dy);
                }
                case 'key': {
                    const keys = wtypeKey(args.key);
                    if (!keys) throw new Error(`Unknown key: ${args.key}`);
                    await run('wtype', keys);
                    return;
                }
                case 'text': {
                    // wtype types characters; line breaks go as Return presses.
                    const lines = args.text.split('\n');
                    for (const [i, line] of lines.entries()) {
                        if (i) await run('wtype', ['-k', 'Return']);
                        if (line) await run('wtype', ['--', line]);
                    }
                    return;
                }
            }
        },
        close() {
            pointer?.close();
            pointer = null;
        },
    };
}
