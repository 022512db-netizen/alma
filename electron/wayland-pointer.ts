/**
 * A second mouse for a wlroots Wayland desktop (Sway, Hyprland, river…):
 * just enough of the Wayland wire protocol to bind
 * zwlr_virtual_pointer_manager_v1 and post motion, buttons and wheel
 * through it. None of these requests carry file descriptors, so a plain
 * unix socket is all it takes; no helper binary, no /dev/uinput.
 */

import net from 'node:net';
import path from 'node:path';

const MANAGER = 'zwlr_virtual_pointer_manager_v1';

export const BTN_LEFT = 0x110;
export const BTN_RIGHT = 0x111;
export const BTN_MIDDLE = 0x112;

// Requests by opcode.
const DISPLAY_SYNC = 0;
const DISPLAY_GET_REGISTRY = 1;
const REGISTRY_BIND = 0;
const MANAGER_CREATE = 0;
const POINTER_MOTION_ABSOLUTE = 1;
const POINTER_BUTTON = 2;
const POINTER_AXIS = 3;
const POINTER_FRAME = 4;
const POINTER_AXIS_SOURCE = 5;

type Arg = { u: number } | { i: number } | { f: number } | { s: string };

function message(object: number, opcode: number, args: Arg[]): Buffer {
    const parts: Buffer[] = [];
    for (const a of args) {
        if ('s' in a) {
            const str = Buffer.from(`${a.s}\0`);
            const len = Buffer.alloc(4);
            len.writeUInt32LE(str.length);
            parts.push(len, str, Buffer.alloc((4 - (str.length % 4)) % 4));
        } else {
            const b = Buffer.alloc(4);
            if ('u' in a) b.writeUInt32LE(a.u >>> 0);
            else if ('i' in a) b.writeInt32LE(a.i | 0);
            else b.writeInt32LE(Math.round(a.f * 256));
            parts.push(b);
        }
    }
    const body = Buffer.concat(parts);
    const head = Buffer.alloc(8);
    head.writeUInt32LE(object);
    head.writeUInt32LE(((8 + body.length) << 16) | opcode, 4);
    return Buffer.concat([head, body]);
}

export interface VirtualPointer {
    /** x/y in the output layout's logical pixels; extent is the layout's size. */
    move(x: number, y: number, width: number, height: number): void;
    button(code: number, pressed: boolean): void;
    /** Pixels along each axis, positive = down/right, like a wheel. */
    scroll(dx: number, dy: number): void;
    close(): void;
    /** The compositor hung up; connect again. */
    readonly closed: boolean;
}

export function waylandSocketPath(): string | null {
    const name = process.env.WAYLAND_DISPLAY;
    if (!name) return null;
    if (path.isAbsolute(name)) return name;
    const dir = process.env.XDG_RUNTIME_DIR;
    return dir ? path.join(dir, name) : null;
}

/**
 * The interfaces the compositor offers (wl_registry globals), e.g.
 * zwlr_screencopy_manager_v1 where grim can grab the screen without asking.
 * Rejects when there is no Wayland display or it does not answer.
 */
export function waylandGlobals(socketPath = waylandSocketPath()): Promise<Set<string>> {
    if (!socketPath) return Promise.reject(new Error('WAYLAND_DISPLAY is not set'));
    return new Promise((resolve, reject) => {
        const sock = net.createConnection(socketPath);
        const REGISTRY = 2;
        const CALLBACK = 3;
        const found = new Set<string>();
        let inbuf = Buffer.alloc(0);
        let settled = false;
        const done = (e: Error | null) => {
            if (settled) return;
            settled = true;
            clearTimeout(timer);
            sock.destroy();
            if (e) reject(e);
            else resolve(found);
        };
        const timer = setTimeout(() => done(new Error('The Wayland compositor did not answer')), 3_000);
        sock.on('error', done);
        sock.on('connect', () => {
            sock.write(message(1, DISPLAY_GET_REGISTRY, [{ u: REGISTRY }]));
            sock.write(message(1, DISPLAY_SYNC, [{ u: CALLBACK }]));
        });
        sock.on('data', (chunk: Buffer) => {
            inbuf = Buffer.concat([inbuf, chunk]);
            while (inbuf.length >= 8) {
                const object = inbuf.readUInt32LE(0);
                const word = inbuf.readUInt32LE(4);
                const size = word >>> 16;
                const opcode = word & 0xffff;
                if (size < 8 || inbuf.length < size) break;
                const body = inbuf.subarray(8, size);
                inbuf = inbuf.subarray(size);
                if (object === REGISTRY && opcode === 0) {
                    const len = body.readUInt32LE(4);
                    found.add(body.subarray(8, 8 + len - 1).toString());
                } else if (object === CALLBACK && opcode === 0) {
                    done(null);
                    return;
                }
            }
        });
        sock.on('close', () => done(new Error('The Wayland connection closed')));
    });
}

/** Connects and binds the virtual pointer; rejects when the compositor has none (GNOME, KDE). */
export function connectVirtualPointer(): Promise<VirtualPointer> {
    const socketPath = waylandSocketPath();
    if (!socketPath) return Promise.reject(new Error('WAYLAND_DISPLAY is not set'));
    return new Promise((resolve, reject) => {
        const sock = net.createConnection(socketPath);
        let inbuf = Buffer.alloc(0);
        let managerName: number | null = null;
        let managerVersion = 1;
        let settled = false;
        const REGISTRY = 2;
        const CALLBACK = 3;
        const MANAGER_ID = 4;
        const POINTER = 5;

        const fail = (e: Error) => {
            if (settled) return;
            settled = true;
            sock.destroy();
            reject(e);
        };
        const timer = setTimeout(() => fail(new Error('The Wayland compositor did not answer')), 3_000);
        const write = (b: Buffer) => {
            if (!sock.destroyed) sock.write(b);
        };
        const now = () => Date.now() >>> 0;

        sock.on('error', fail);
        sock.on('connect', () => {
            write(message(1, DISPLAY_GET_REGISTRY, [{ u: REGISTRY }]));
            write(message(1, DISPLAY_SYNC, [{ u: CALLBACK }]));
        });
        sock.on('data', (chunk: Buffer) => {
            inbuf = Buffer.concat([inbuf, chunk]);
            while (inbuf.length >= 8) {
                const object = inbuf.readUInt32LE(0);
                const word = inbuf.readUInt32LE(4);
                const size = word >>> 16;
                const opcode = word & 0xffff;
                if (size < 8 || inbuf.length < size) break;
                const body = inbuf.subarray(8, size);
                inbuf = inbuf.subarray(size);
                if (object === 1 && opcode === 0) {
                    // wl_display.error(object, code, message)
                    const len = body.readUInt32LE(8);
                    fail(new Error(`Wayland error: ${body.subarray(12, 12 + len - 1).toString()}`));
                } else if (object === REGISTRY && opcode === 0) {
                    // wl_registry.global(name, interface, version)
                    const name = body.readUInt32LE(0);
                    const len = body.readUInt32LE(4);
                    const iface = body.subarray(8, 8 + len - 1).toString();
                    const version = body.readUInt32LE(8 + len + ((4 - (len % 4)) % 4));
                    if (iface === MANAGER) {
                        managerName = name;
                        managerVersion = Math.min(version, 2);
                    }
                } else if (object === CALLBACK && opcode === 0 && !settled) {
                    clearTimeout(timer);
                    if (managerName === null) {
                        fail(new Error('This Wayland desktop has no virtual pointer (only wlroots compositors such as Sway and Hyprland do)'));
                        return;
                    }
                    write(message(REGISTRY, REGISTRY_BIND, [{ u: managerName }, { s: MANAGER }, { u: managerVersion }, { u: MANAGER_ID }]));
                    write(message(MANAGER_ID, MANAGER_CREATE, [{ u: 0 }, { u: POINTER }]));
                    settled = true;
                    resolve({
                        move(x, y, width, height) {
                            const w = Math.max(1, Math.round(width));
                            const h = Math.max(1, Math.round(height));
                            const cx = Math.min(w - 1, Math.max(0, Math.round(x)));
                            const cy = Math.min(h - 1, Math.max(0, Math.round(y)));
                            write(message(POINTER, POINTER_MOTION_ABSOLUTE, [{ u: now() }, { u: cx }, { u: cy }, { u: w }, { u: h }]));
                            write(message(POINTER, POINTER_FRAME, []));
                        },
                        button(code, pressed) {
                            write(message(POINTER, POINTER_BUTTON, [{ u: now() }, { u: code }, { u: pressed ? 1 : 0 }]));
                            write(message(POINTER, POINTER_FRAME, []));
                        },
                        scroll(dx, dy) {
                            if (managerVersion >= 2) write(message(POINTER, POINTER_AXIS_SOURCE, [{ u: 0 }]));
                            if (dy) write(message(POINTER, POINTER_AXIS, [{ u: now() }, { u: 0 }, { f: dy }]));
                            if (dx) write(message(POINTER, POINTER_AXIS, [{ u: now() }, { u: 1 }, { f: dx }]));
                            write(message(POINTER, POINTER_FRAME, []));
                        },
                        close() {
                            sock.destroy();
                        },
                        get closed() {
                            return sock.destroyed;
                        },
                    });
                }
            }
        });
        sock.on('close', () => fail(new Error('The Wayland connection closed')));
    });
}
