/**
 * A small X11 client that grabs the screen: what the headless alma-server
 * does on an X11 desktop when no Alma app runs there to grab it (X:
 * @shenggxhz ran alma-server on its own under GNOME on Xorg, and the phone
 * could only say to open the app).
 *
 * Pure Node, no native module and no tool to install: the X socket for
 * $DISPLAY, MIT-MAGIC-COOKIE-1 from $XAUTHORITY (or ~/.Xauthority), the
 * root window's pixels through GetImage (ZPixmap) in strips, and the
 * monitors through RandR 1.5 where the server has it. The picture is
 * scaled down and made a JPEG with jpeg-js.
 */

import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import jpeg from 'jpeg-js';

export interface XDisplayName {
    /** Empty (or "unix") for the local socket. */
    host: string;
    display: number;
    screen: number;
}

/** ":0", ":1.0", "unix:10", "localhost:10.0"; null for anything else. */
export function parseXDisplay(name: string | undefined): XDisplayName | null {
    const m = /^([^:]*):(\d+)(?:\.(\d+))?$/.exec((name ?? '').trim());
    if (!m) return null;
    return { host: m[1], display: Number(m[2]), screen: m[3] ? Number(m[3]) : 0 };
}

export interface XauthEntry {
    family: number;
    address: Buffer;
    number: string;
    name: string;
    data: Buffer;
}

const FAMILY_INTERNET = 0;
const FAMILY_LOCAL = 256;
const FAMILY_WILD = 65535;
const MIT_COOKIE = 'MIT-MAGIC-COOKIE-1';

/** The entries of an Xauthority file (big-endian, length-prefixed fields). */
export function parseXauthority(buf: Buffer): XauthEntry[] {
    const out: XauthEntry[] = [];
    let at = 0;
    const field = (): Buffer | null => {
        if (at + 2 > buf.length) return null;
        const n = buf.readUInt16BE(at);
        if (at + 2 + n > buf.length) return null;
        const b = buf.subarray(at + 2, at + 2 + n);
        at += 2 + n;
        return b;
    };
    while (at + 2 <= buf.length) {
        const family = buf.readUInt16BE(at);
        at += 2;
        const address = field();
        const number = field();
        const name = field();
        const data = field();
        if (!address || !number || !name || !data) break;
        out.push({ family, address, number: number.toString('latin1'), name: name.toString('latin1'), data });
    }
    return out;
}

/** The cookie for this display, as libXau would pick it; null when there is none. */
export function pickXauthCookie(entries: XauthEntry[], d: XDisplayName, hostname = os.hostname()): Buffer | null {
    const local = !d.host || d.host === 'unix';
    const fits = entries.filter(e => e.name === MIT_COOKIE && (e.number === String(d.display) || e.number === ''));
    const rank = (e: XauthEntry): number => {
        const addr = e.address.toString('latin1');
        if (e.family === FAMILY_WILD) return 2;
        if (local || d.host === 'localhost') {
            if (e.family === FAMILY_LOCAL && addr === hostname) return 3;
        } else if (e.family === FAMILY_LOCAL && addr === d.host) return 3;
        if (!local && e.family === FAMILY_INTERNET && e.address.length === 4 && e.address.join('.') === d.host) return 3;
        // A hostname that changed since the login still names this computer's display.
        return e.family === FAMILY_LOCAL ? 1 : 0;
    };
    const best = fits.map(e => ({ e, r: rank(e) })).sort((a, b) => b.r - a.r)[0];
    return best && best.r > 0 ? best.e.data : null;
}

const pad4 = (n: number) => (4 - (n % 4)) % 4;

/** The connection setup request (little-endian), with a cookie when there is one. */
export function setupRequest(cookie: Buffer | null): Buffer {
    const name = cookie ? Buffer.from(MIT_COOKIE, 'latin1') : Buffer.alloc(0);
    const data = cookie ?? Buffer.alloc(0);
    const b = Buffer.alloc(12 + name.length + pad4(name.length) + data.length + pad4(data.length));
    b[0] = 0x6c; // 'l': little-endian
    b.writeUInt16LE(11, 2);
    b.writeUInt16LE(0, 4);
    b.writeUInt16LE(name.length, 6);
    b.writeUInt16LE(data.length, 8);
    name.copy(b, 12);
    data.copy(b, 12 + name.length + pad4(name.length));
    return b;
}

export interface XVisual {
    id: number;
    redMask: number;
    greenMask: number;
    blueMask: number;
}

export interface XScreen {
    root: number;
    width: number;
    height: number;
    rootDepth: number;
    rootVisual: XVisual | null;
}

export interface XSetup {
    /** Who made the server and its release ("The X.Org Foundation", 12101011). */
    vendor: string;
    release: number;
    imageByteOrder: 'LE' | 'BE';
    /** Bits per pixel and scanline padding (bits) per depth, as ZPixmap lays pixels out. */
    formats: Map<number, { bpp: number; pad: number }>;
    screens: XScreen[];
    maxRequestLength: number;
}

/** The server's answer to the setup request; throws its reason when it refused. */
export function parseSetupReply(b: Buffer): XSetup {
    const status = b[0];
    if (status !== 1) {
        const reason = status === 0 ? b.toString('latin1', 8, 8 + b[1]) : b.toString('latin1', 8).replace(/\0+$/, '');
        throw new Error(reason.trim() || (status === 2 ? 'the X server asks for more authentication' : 'the X server refused the connection'));
    }
    const release = b.readUInt32LE(8);
    const vendorLen = b.readUInt16LE(24);
    const maxRequestLength = b.readUInt16LE(26);
    const nScreens = b[28];
    const nFormats = b[29];
    const imageByteOrder = b[30] === 0 ? 'LE' : 'BE';
    const vendor = b.toString('latin1', 40, 40 + vendorLen).replace(/\0+$/, '');
    let at = 40 + vendorLen + pad4(vendorLen);
    const formats = new Map<number, { bpp: number; pad: number }>();
    for (let i = 0; i < nFormats; i++, at += 8) formats.set(b[at], { bpp: b[at + 1], pad: b[at + 2] });
    const screens: XScreen[] = [];
    for (let s = 0; s < nScreens; s++) {
        const root = b.readUInt32LE(at);
        const width = b.readUInt16LE(at + 20);
        const height = b.readUInt16LE(at + 22);
        const rootVisualId = b.readUInt32LE(at + 32);
        const rootDepth = b[at + 38];
        const nDepths = b[at + 39];
        at += 40;
        let rootVisual: XVisual | null = null;
        for (let d = 0; d < nDepths; d++) {
            const nVisuals = b.readUInt16LE(at + 2);
            at += 8;
            for (let v = 0; v < nVisuals; v++, at += 24) {
                if (b.readUInt32LE(at) === rootVisualId) {
                    rootVisual = { id: rootVisualId, redMask: b.readUInt32LE(at + 8), greenMask: b.readUInt32LE(at + 12), blueMask: b.readUInt32LE(at + 16) };
                }
            }
        }
        screens.push({ root, width, height, rootDepth, rootVisual });
    }
    return { vendor, release, imageByteOrder, formats, screens, maxRequestLength };
}

/** GetImage (opcode 73) of a rectangle of `drawable`, ZPixmap, all planes. */
export function getImageRequest(drawable: number, x: number, y: number, width: number, height: number): Buffer {
    const b = Buffer.alloc(20);
    b[0] = 73;
    b[1] = 2; // ZPixmap
    b.writeUInt16LE(5, 2);
    b.writeUInt32LE(drawable, 4);
    b.writeInt16LE(x, 8);
    b.writeInt16LE(y, 10);
    b.writeUInt16LE(width, 12);
    b.writeUInt16LE(height, 14);
    b.writeUInt32LE(0xffffffff, 16);
    return b;
}

/** GetGeometry (opcode 14): the root's size as it is now (RandR resizes it). */
function getGeometryRequest(drawable: number): Buffer {
    const b = Buffer.alloc(8);
    b[0] = 14;
    b.writeUInt16LE(2, 2);
    b.writeUInt32LE(drawable, 4);
    return b;
}

function queryExtensionRequest(name: string): Buffer {
    const n = Buffer.from(name, 'latin1');
    const b = Buffer.alloc(8 + n.length + pad4(n.length));
    b[0] = 98;
    b.writeUInt16LE(b.length / 4, 2);
    b.writeUInt16LE(n.length, 4);
    n.copy(b, 8);
    return b;
}

function getAtomNameRequest(atom: number): Buffer {
    const b = Buffer.alloc(8);
    b[0] = 17;
    b.writeUInt16LE(2, 2);
    b.writeUInt32LE(atom, 4);
    return b;
}

function rrQueryVersionRequest(major: number): Buffer {
    const b = Buffer.alloc(12);
    b[0] = major;
    b[1] = 0;
    b.writeUInt16LE(3, 2);
    b.writeUInt32LE(1, 4);
    b.writeUInt32LE(5, 8);
    return b;
}

function rrGetMonitorsRequest(major: number, root: number): Buffer {
    const b = Buffer.alloc(12);
    b[0] = major;
    b[1] = 42;
    b.writeUInt16LE(3, 2);
    b.writeUInt32LE(root, 4);
    b[8] = 1; // active monitors only
    return b;
}

export interface XMonitor {
    name: string;
    x: number;
    y: number;
    width: number;
    height: number;
    primary: boolean;
}

/** RRGetMonitors' reply: the monitors, their names still atoms. */
export function parseMonitorsReply(b: Buffer): Array<Omit<XMonitor, 'name'> & { atom: number }> {
    const n = b.readUInt32LE(12);
    const out: Array<Omit<XMonitor, 'name'> & { atom: number }> = [];
    let at = 32;
    for (let i = 0; i < n && at + 24 <= b.length; i++) {
        const nOutputs = b.readUInt16LE(at + 6);
        out.push({
            atom: b.readUInt32LE(at),
            primary: b[at + 4] !== 0,
            x: b.readInt16LE(at + 8),
            y: b.readInt16LE(at + 10),
            width: b.readUInt16LE(at + 12),
            height: b.readUInt16LE(at + 14),
        });
        at += 24 + 4 * nOutputs;
    }
    return out;
}

/** Bit position and width of a channel mask (0xff0000 -> shift 16, 8 bits). */
function maskShape(mask: number): { shift: number; bits: number } {
    if (!mask) return { shift: 0, bits: 0 };
    let shift = 0;
    while (!((mask >>> shift) & 1)) shift++;
    let bits = 0;
    while ((mask >>> (shift + bits)) & 1) bits++;
    return { shift, bits };
}

/**
 * ZPixmap rows as tightly packed RGBA, written into `out` from row `y0`.
 * 32-bit pixels with the usual 0xRRGGBB masks take the quick path.
 */
export function zpixmapToRgba(
    src: Buffer,
    width: number,
    rows: number,
    fmt: { bpp: number; pad: number; byteOrder: 'LE' | 'BE'; visual: Pick<XVisual, 'redMask' | 'greenMask' | 'blueMask'> },
    out: Buffer,
    y0 = 0
): void {
    const stride = Math.ceil((width * fmt.bpp) / fmt.pad) * (fmt.pad / 8);
    const { redMask, greenMask, blueMask } = fmt.visual;
    if (fmt.bpp === 32 && redMask === 0xff0000 && greenMask === 0xff00 && blueMask === 0xff) {
        const [r, g, bl] = fmt.byteOrder === 'LE' ? [2, 1, 0] : [1, 2, 3];
        for (let y = 0; y < rows; y++) {
            let s = y * stride;
            let o = (y0 + y) * width * 4;
            for (let x = 0; x < width; x++, s += 4, o += 4) {
                out[o] = src[s + r];
                out[o + 1] = src[s + g];
                out[o + 2] = src[s + bl];
                out[o + 3] = 255;
            }
        }
        return;
    }
    if (fmt.bpp !== 32 && fmt.bpp !== 24 && fmt.bpp !== 16) throw new Error(`can't read ${fmt.bpp}-bit pixels`);
    const bytes = fmt.bpp / 8;
    const le = fmt.byteOrder === 'LE';
    const chans = [maskShape(redMask), maskShape(greenMask), maskShape(blueMask)].map(c => ({ ...c, max: c.bits ? 2 ** c.bits - 1 : 1 }));
    for (let y = 0; y < rows; y++) {
        let s = y * stride;
        let o = (y0 + y) * width * 4;
        for (let x = 0; x < width; x++, s += bytes, o += 4) {
            let p = 0;
            for (let k = 0; k < bytes; k++) p += src[s + (le ? k : bytes - 1 - k)] * 2 ** (8 * k);
            for (let c = 0; c < 3; c++) {
                const ch = chans[c];
                out[o + c] = ch.bits ? Math.round(((Math.floor(p / 2 ** ch.shift) % 2 ** ch.bits) * 255) / ch.max) : 0;
            }
            out[o + 3] = 255;
        }
    }
}

/** RGBA scaled down to `w`×`h` by averaging the source pixels each one covers. */
export function downscaleRgba(src: Buffer, sw: number, sh: number, w: number, h: number): Buffer {
    if (w === sw && h === sh) return src;
    const out = Buffer.alloc(w * h * 4);
    const xs = new Int32Array(w + 1);
    for (let x = 0; x <= w; x++) xs[x] = Math.min(sw, Math.floor((x * sw) / w));
    const acc = new Float64Array(w * 3);
    const cnt = new Float64Array(w);
    for (let y = 0; y < h; y++) {
        const y0 = Math.floor((y * sh) / h);
        const y1 = Math.max(y0 + 1, Math.min(sh, Math.floor(((y + 1) * sh) / h)));
        acc.fill(0);
        cnt.fill(0);
        for (let sy = y0; sy < y1; sy++) {
            const row = sy * sw * 4;
            for (let x = 0; x < w; x++) {
                const a = xs[x];
                const b = Math.max(a + 1, xs[x + 1]);
                let r = 0,
                    g = 0,
                    bl = 0;
                for (let sx = a, i = row + a * 4; sx < b; sx++, i += 4) {
                    r += src[i];
                    g += src[i + 1];
                    bl += src[i + 2];
                }
                acc[x * 3] += r;
                acc[x * 3 + 1] += g;
                acc[x * 3 + 2] += bl;
                cnt[x] += b - a;
            }
        }
        for (let x = 0, o = y * w * 4; x < w; x++, o += 4) {
            out[o] = Math.round(acc[x * 3] / cnt[x]);
            out[o + 1] = Math.round(acc[x * 3 + 1] / cnt[x]);
            out[o + 2] = Math.round(acc[x * 3 + 2] / cnt[x]);
            out[o + 3] = 255;
        }
    }
    return out;
}

/** The brightest a channel may be in a picture taken as black. */
const BLACK_LEVEL = 16;

/**
 * Whether RGBA pixels are all black, not one of them lit. What X hands out
 * for a desktop it doesn't hold itself: Xwayland's root under a Wayland
 * compositor, a GPU compositor's output that never reaches the root. A
 * real desktop, even a dark one, has text and icons somewhere.
 */
export function rgbaIsBlack(rgba: Buffer): boolean {
    for (let i = 0; i < rgba.length; i += 4) {
        if (rgba[i] > BLACK_LEVEL || rgba[i + 1] > BLACK_LEVEL || rgba[i + 2] > BLACK_LEVEL) return false;
    }
    return true;
}

/** About this many bytes of pixels per GetImage, so no one reply is huge. */
const STRIP_BYTES = 4 * 1024 * 1024;
const CONNECT_TIMEOUT_MS = 5_000;
const REPLY_TIMEOUT_MS = 10_000;

export interface Rect {
    x: number;
    y: number;
    width: number;
    height: number;
}

export interface X11Grabber {
    readonly width: number;
    readonly height: number;
    readonly closed: boolean;
    /** The server is Xwayland: its root shows only X windows, black around them. */
    readonly xwayland: boolean;
    /** The server and its pixels, for the log ("The X.Org Foundation 12101011, 1920x1080, depth 24 …"). */
    describe(): string;
    /** The active monitors (RandR 1.5); empty where the server can't say. */
    monitors(): Promise<XMonitor[]>;
    /** A rectangle of the root window, full size, as RGBA. */
    grab(rect?: Rect): Promise<{ width: number; height: number; rgba: Buffer }>;
    /** A JPEG (base64) of a rectangle, at most `maxWidth` wide; `black` when not one pixel of it was lit. */
    shot(args: { maxWidth: number; quality: number; rect?: Rect }): Promise<{ data: string; width: number; height: number; black: boolean }>;
    close(): void;
}

export interface X11Options {
    display?: string;
    xauthority?: string;
    /** Opens the stream to the server (tests); by default the X socket for `display`. */
    connect?: (d: XDisplayName) => Promise<net.Socket>;
    hostname?: string;
}

function connectSocket(opts: net.NetConnectOpts): Promise<net.Socket> {
    return new Promise((resolve, reject) => {
        const s = net.connect(opts);
        const timer = setTimeout(() => {
            s.destroy();
            reject(new Error('timed out'));
        }, CONNECT_TIMEOUT_MS);
        s.once('connect', () => {
            clearTimeout(timer);
            resolve(s);
        });
        s.once('error', e => {
            clearTimeout(timer);
            reject(e);
        });
    });
}

/** The X server's socket: /tmp/.X11-unix/X<n> (or its abstract twin), TCP 6000+n for host:n. */
async function connectX(d: XDisplayName): Promise<net.Socket> {
    if (d.host && d.host !== 'unix') return connectSocket({ host: d.host, port: 6000 + d.display });
    const file = `/tmp/.X11-unix/X${d.display}`;
    try {
        return await connectSocket({ path: file });
    } catch (e) {
        if (process.platform !== 'linux') throw e;
        // A sandbox without /tmp/.X11-unix still reaches the abstract socket.
        return connectSocket({ path: `\0${file}` }).catch(() => Promise.reject(e));
    }
}

function readCookie(d: XDisplayName, opts: X11Options): Buffer | null {
    const file = opts.xauthority ?? (process.env.XAUTHORITY || path.join(os.homedir(), '.Xauthority'));
    try {
        return pickXauthCookie(parseXauthority(fs.readFileSync(file)), d, opts.hostname);
    } catch {
        // No file: the server may let this user in without one (xhost +SI:localuser).
        return null;
    }
}

/** Connects to $DISPLAY (or `opts.display`) and answers grabs of its root window. */
export async function openX11Grabber(opts: X11Options = {}): Promise<X11Grabber> {
    const name = opts.display ?? process.env.DISPLAY;
    const d = parseXDisplay(name);
    if (!d) throw new Error(`can't read the display name ${JSON.stringify(name ?? '')}`);
    const sock = await (opts.connect ?? connectX)(d);
    return new Connection(sock, d, readCookie(d, opts)).ready();
}

interface Pending {
    resolve(b: Buffer): void;
    reject(e: Error): void;
}

const X_ERRORS: Record<number, string> = {
    2: 'BadValue',
    3: 'BadWindow',
    8: 'BadMatch',
    9: 'BadDrawable',
    11: 'BadAlloc',
    16: 'BadLength',
    17: 'BadImplementation',
};

class Connection implements X11Grabber {
    width = 0;
    height = 0;
    closed = false;
    xwayland = false;
    private chunks: Buffer[] = [];
    private avail = 0;
    private setup: XSetup | null = null;
    private screen!: XScreen;
    private seq = 0;
    private pending = new Map<number, Pending>();
    private onSetup: Pending | null = null;
    private randr: Promise<number | null> | null = null;
    private failure: Error | null = null;

    constructor(
        private readonly sock: net.Socket,
        private readonly d: XDisplayName,
        private readonly cookie: Buffer | null
    ) {
        sock.on('data', chunk => {
            this.chunks.push(chunk);
            this.avail += chunk.length;
            try {
                this.drain();
            } catch (e) {
                this.fail(e instanceof Error ? e : new Error(String(e)));
            }
        });
        sock.on('error', e => this.fail(e));
        sock.on('close', () => this.fail(new Error('the X server closed the connection')));
    }

    async ready(): Promise<this> {
        // A server that takes the connection and never answers it would
        // otherwise hold the screen's opening (and the phone) for good.
        const timer = setTimeout(() => this.fail(new Error('the X server did not answer the connection in time')), REPLY_TIMEOUT_MS);
        const reply = await new Promise<Buffer>((resolve, reject) => {
            this.onSetup = { resolve, reject };
            this.sock.write(setupRequest(this.cookie));
        }).finally(() => clearTimeout(timer));
        const setup = parseSetupReply(reply);
        const screen = setup.screens[this.d.screen] ?? setup.screens[0];
        if (!screen) throw new Error('the X server has no screens');
        if (!screen.rootVisual) throw new Error("the X server didn't describe its root visual");
        this.setup = setup;
        this.screen = screen;
        this.width = screen.width;
        this.height = screen.height;
        // Xwayland's root under GNOME/KDE on Wayland is black but for X windows.
        const xwl = await this.request(queryExtensionRequest('XWAYLAND')).catch(() => null);
        this.xwayland = !!xwl?.[8];
        return this;
    }

    describe(): string {
        const setup = this.setup!;
        const s = this.screen;
        const fmt = setup.formats.get(s.rootDepth);
        const v = s.rootVisual;
        const hex = (n: number | undefined) => (n ?? 0).toString(16);
        return (
            `${setup.vendor || 'unknown vendor'} ${setup.release}${this.xwayland ? ' (Xwayland)' : ''}, ${s.width}x${s.height}, depth ${s.rootDepth}` +
            (fmt ? `, ${fmt.bpp} bpp ${setup.imageByteOrder}` : '') +
            `, masks ${hex(v?.redMask)}/${hex(v?.greenMask)}/${hex(v?.blueMask)}`
        );
    }

    close(): void {
        this.fail(new Error('closed'));
    }

    private fail(e: Error): void {
        if (!this.failure) this.failure = e;
        this.closed = true;
        this.sock.destroy();
        this.onSetup?.reject(e);
        this.onSetup = null;
        for (const p of this.pending.values()) p.reject(e);
        this.pending.clear();
    }

    /** The first `n` bytes in one buffer, without taking them. */
    private peek(n: number): Buffer {
        if (this.chunks[0].length < n) {
            let k = 0;
            for (let have = 0; have < n; k++) have += this.chunks[k].length;
            this.chunks.splice(0, k, Buffer.concat(this.chunks.slice(0, k)));
        }
        return this.chunks[0].subarray(0, n);
    }

    private take(n: number): Buffer {
        const b = this.peek(n);
        const head = this.chunks[0];
        if (head.length === n) this.chunks.shift();
        else this.chunks[0] = head.subarray(n);
        this.avail -= n;
        return b;
    }

    private drain(): void {
        if (this.onSetup) {
            if (this.avail < 8) return;
            const total = 8 + this.peek(8).readUInt16LE(6) * 4;
            if (this.avail < total) return;
            const p = this.onSetup;
            this.onSetup = null;
            p.resolve(Buffer.from(this.take(total)));
        }
        while (this.avail >= 32) {
            const head = this.peek(32);
            const kind = head[0] & 0x7f;
            const total = kind === 1 || kind === 35 ? 32 + head.readUInt32LE(4) * 4 : 32;
            if (this.avail < total) return;
            const packet = this.take(total);
            const seq = packet.readUInt16LE(2);
            if (kind === 0) {
                const p = this.pending.get(seq);
                this.pending.delete(seq);
                const code = packet[1];
                p?.reject(new Error(`X error ${X_ERRORS[code] ?? code} (request ${packet[10]})`));
            } else if (kind === 1) {
                const p = this.pending.get(seq);
                this.pending.delete(seq);
                p?.resolve(packet);
            }
            // Events: none asked for; skipped.
        }
    }

    private request(req: Buffer): Promise<Buffer> {
        if (this.closed) return Promise.reject(this.failure ?? new Error('closed'));
        this.seq = (this.seq + 1) & 0xffff;
        const seq = this.seq;
        return new Promise<Buffer>((resolve, reject) => {
            const timer = setTimeout(() => {
                this.fail(new Error('the X server did not answer in time'));
            }, REPLY_TIMEOUT_MS);
            this.pending.set(seq, {
                resolve: b => {
                    clearTimeout(timer);
                    resolve(b);
                },
                reject: e => {
                    clearTimeout(timer);
                    reject(e);
                },
            });
            this.sock.write(req);
        });
    }

    private randrOpcode(): Promise<number | null> {
        this.randr ??= (async () => {
            const ext = await this.request(queryExtensionRequest('RANDR'));
            if (!ext[8]) return null;
            const major = ext[9];
            const v = await this.request(rrQueryVersionRequest(major));
            const [maj, min] = [v.readUInt32LE(8), v.readUInt32LE(12)];
            return maj > 1 || (maj === 1 && min >= 5) ? major : null;
        })().catch(() => null);
        return this.randr;
    }

    async monitors(): Promise<XMonitor[]> {
        const major = await this.randrOpcode();
        if (major === null) return [];
        const list = parseMonitorsReply(await this.request(rrGetMonitorsRequest(major, this.screen.root)));
        return Promise.all(
            list.map(async ({ atom, ...m }, i) => {
                const r = atom ? await this.request(getAtomNameRequest(atom)).catch(() => null) : null;
                const name = r ? r.toString('latin1', 32, 32 + r.readUInt16LE(8)) : `Display ${i + 1}`;
                return { name, ...m };
            })
        );
    }

    /**
     * The root's size now. The setup's is the size at connecting: a monitor
     * plugged in or out, a resolution or a VM window changed since makes it
     * bigger or smaller, and a GetImage past the real edge is BadMatch on
     * every frame after (a picture that never comes).
     */
    private async refreshSize(): Promise<void> {
        let r: Buffer;
        try {
            r = await this.request(getGeometryRequest(this.screen.root));
        } catch (e) {
            if (this.closed) throw e;
            return; // keep the size it had
        }
        const [width, height] = [r.readUInt16LE(16), r.readUInt16LE(18)];
        if (width > 0 && height > 0) {
            this.screen = { ...this.screen, width, height };
            this.width = width;
            this.height = height;
        }
    }

    async grab(rect?: Rect): Promise<{ width: number; height: number; rgba: Buffer }> {
        const setup = this.setup!;
        await this.refreshSize();
        const s = this.screen;
        // Clamped to the root: GetImage outside it is BadMatch.
        const x = Math.max(0, Math.min(s.width - 1, Math.round(rect?.x ?? 0)));
        const y = Math.max(0, Math.min(s.height - 1, Math.round(rect?.y ?? 0)));
        const width = Math.max(1, Math.min(s.width - x, Math.round(rect?.width ?? s.width)));
        const height = Math.max(1, Math.min(s.height - y, Math.round(rect?.height ?? s.height)));
        const fmt = setup.formats.get(s.rootDepth);
        if (!fmt) throw new Error(`the X server has no pixel format for depth ${s.rootDepth}`);
        const stride = Math.ceil((width * fmt.bpp) / fmt.pad) * (fmt.pad / 8);
        const rowsPer = Math.max(1, Math.floor(STRIP_BYTES / stride));
        const rgba = Buffer.alloc(width * height * 4);
        const strips: Promise<void>[] = [];
        for (let y0 = 0; y0 < height; y0 += rowsPer) {
            const rows = Math.min(rowsPer, height - y0);
            strips.push(
                this.request(getImageRequest(s.root, x, y + y0, width, rows)).then(reply => {
                    const data = reply.subarray(32);
                    if (data.length < stride * rows) throw new Error('short GetImage reply');
                    zpixmapToRgba(data, width, rows, { ...fmt, byteOrder: setup.imageByteOrder, visual: s.rootVisual! }, rgba, y0);
                })
            );
        }
        await Promise.all(strips);
        return { width, height, rgba };
    }

    async shot(args: { maxWidth: number; quality: number; rect?: Rect }): Promise<{ data: string; width: number; height: number; black: boolean }> {
        const img = await this.grab(args.rect);
        const black = rgbaIsBlack(img.rgba);
        const width = Math.max(1, Math.min(img.width, Math.round(args.maxWidth)));
        const height = Math.max(1, Math.round((img.height * width) / img.width));
        const rgba = downscaleRgba(img.rgba, img.width, img.height, width, height);
        const q = Math.round(Math.max(0.05, Math.min(1, args.quality)) * 100);
        const encoded = jpeg.encode({ data: rgba, width, height }, q);
        return { data: Buffer.from(encoded.data).toString('base64'), width, height, black };
    }
}
