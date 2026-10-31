/**
 * The Linux side of `/ws/screen`: what the macOS helper does there, done
 * with what an X11 desktop already has. Frames are desktopCapturer
 * thumbnails (Chromium's own X11 grab, no prompt); the mouse and keyboard
 * go through xdotool, the way a second mouse and keyboard would.
 *
 * Wayland is not covered: grabbing its screen or posting input from
 * outside the compositor goes through a portal that asks the person at the
 * computer every time, which defeats driving it from somewhere else.
 */

import { desktopCapturer, screen } from 'electron';
import { execFile } from 'node:child_process';
import type { RemoteInputArgs } from './tools/computerUseManager';
import type { IabFrame } from './tools/iabManager';

/** Wheel pixels per xdotool wheel click. */
const WHEEL_STEP_PX = 40;

/** Why this Linux session can't stream its screen, or null when it can. */
export function linuxScreenProblem(): string | null {
    if (process.env.XDG_SESSION_TYPE === 'wayland' || process.env.WAYLAND_DISPLAY) {
        return 'Screen streaming on Linux needs an X11 (Xorg) session; Wayland is not supported yet';
    }
    if (!process.env.DISPLAY) return 'Screen streaming on Linux needs an X11 display (DISPLAY is not set)';
    return null;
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

function xdotool(args: string[]): Promise<void> {
    return new Promise((resolve, reject) => {
        execFile('xdotool', args, { timeout: 5_000 }, err => {
            if (!err) return resolve();
            if ((err as NodeJS.ErrnoException).code === 'ENOENT') {
                return reject(new Error('Install xdotool on this computer to control it (e.g. sudo apt install xdotool)'));
            }
            reject(err);
        });
    });
}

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
