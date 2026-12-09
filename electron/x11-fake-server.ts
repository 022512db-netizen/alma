/**
 * Just enough of an X server for tests of x11-grab.ts and what is built on it
 * (screen-linux.ts openX11Screen, the phone's /ws/screen): no test runs
 * against a real X display, and none of this is in the server's bundle.
 */

import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import type { XDisplayName } from './x11-grab';

export const COOKIE = Buffer.from('00112233445566778899aabbccddeeff', 'hex');

export function xauthEntry(family: number, address: string, number: string, name: string, data: Buffer): Buffer {
    const field = (b: Buffer) => Buffer.concat([Buffer.from([b.length >> 8, b.length & 255]), b]);
    return Buffer.concat([
        Buffer.from([family >> 8, family & 255]),
        field(Buffer.from(address)),
        field(Buffer.from(number)),
        field(Buffer.from(name)),
        field(data),
    ]);
}

const pad4 = (n: number) => (4 - (n % 4)) % 4;

/** The pixel the fake server has at (x, y): red = x, green = y, blue 0x80. */
export const pixel = (x: number, y: number) => [x & 255, y & 255, 0x80];

export interface FakeOptions {
    width: number;
    height: number;
    cookie?: Buffer | null;
    randr?: boolean;
    monitors?: Array<{ name: string; x: number; y: number; width: number; height: number; primary?: boolean }>;
    /** Takes the connection and never answers it. */
    silent?: boolean;
    /** Says it is Xwayland (has the XWAYLAND extension). */
    xwayland?: boolean;
    /** Its root is black, as Xwayland's is or a compositor X can't read (all but invisible noise). */
    black?: boolean;
    /** Added to every pixel's blue: a screen that changed (may change while connected). */
    shift?: number;
}

/**
 * Just enough of an X server: setup, GetGeometry, GetImage (depth 24, 32 bpp,
 * LSBFirst; BadMatch past the root's edge), QueryExtension, RandR 1.6,
 * GetAtomName. `o.width`/`o.height` may change while connected (a resize).
 */
export function fakeXServer(o: FakeOptions) {
    const getImages: Array<{ x: number; y: number; width: number; height: number; format: number }> = [];
    const atoms = new Map<number, string>();
    (o.monitors ?? []).forEach((m, i) => atoms.set(300 + i, m.name));
    const server = net.createServer(sock => {
        let buf = Buffer.alloc(0);
        let setUp = false;
        let seq = 0;
        const reply = (body: Buffer, extra: Buffer = Buffer.alloc(0)) => {
            const head = Buffer.alloc(32);
            body.copy(head);
            head[0] = 1;
            head.writeUInt16LE(seq, 2);
            head.writeUInt32LE(extra.length / 4, 4);
            sock.write(Buffer.concat([head, extra]));
        };
        sock.on('data', chunk => {
            buf = Buffer.concat([buf, chunk]);
            if (!setUp) {
                if (o.silent || buf.length < 12) return;
                const nameLen = buf.readUInt16LE(6);
                const dataLen = buf.readUInt16LE(8);
                const total = 12 + nameLen + pad4(nameLen) + dataLen + pad4(dataLen);
                if (buf.length < total) return;
                const name = buf.toString('latin1', 12, 12 + nameLen);
                const data = buf.subarray(12 + nameLen + pad4(nameLen), 12 + nameLen + pad4(nameLen) + dataLen);
                buf = buf.subarray(total);
                setUp = true;
                if (o.cookie && (name !== 'MIT-MAGIC-COOKIE-1' || !data.equals(o.cookie))) {
                    const reason = Buffer.from('Authorization required, but no authorization protocol specified');
                    const r = Buffer.alloc(8 + reason.length + pad4(reason.length));
                    r[0] = 0;
                    r[1] = reason.length;
                    r.writeUInt16LE(11, 2);
                    r.writeUInt16LE((reason.length + pad4(reason.length)) / 4, 6);
                    reason.copy(r, 8);
                    sock.end(r);
                    return;
                }
                const vendor = Buffer.from('Fake');
                const body = Buffer.alloc(32 + vendor.length + 8 + 40 + 8 + 24);
                body.writeUInt16LE(vendor.length, 16); // offset 24 of the reply
                body.writeUInt16LE(65535, 18);
                body[20] = 1; // screens
                body[21] = 1; // formats
                body[22] = 0; // LSBFirst
                vendor.copy(body, 32);
                let at = 32 + vendor.length;
                body[at] = 24;
                body[at + 1] = 32;
                body[at + 2] = 32;
                at += 8;
                body.writeUInt32LE(0x1e1, at); // root
                body.writeUInt16LE(o.width, at + 20);
                body.writeUInt16LE(o.height, at + 22);
                body.writeUInt32LE(0x21, at + 32); // root visual
                body[at + 38] = 24;
                body[at + 39] = 1;
                at += 40;
                body[at] = 24;
                body.writeUInt16LE(1, at + 2);
                at += 8;
                body.writeUInt32LE(0x21, at);
                body[at + 4] = 4; // TrueColor
                body.writeUInt32LE(0xff0000, at + 8);
                body.writeUInt32LE(0xff00, at + 12);
                body.writeUInt32LE(0xff, at + 16);
                const head = Buffer.alloc(8);
                head[0] = 1;
                head.writeUInt16LE(11, 2);
                head.writeUInt16LE(body.length / 4, 6);
                sock.write(Buffer.concat([head, body]));
            }
            while (buf.length >= 4 && buf.length >= buf.readUInt16LE(2) * 4) {
                const req = buf.subarray(0, buf.readUInt16LE(2) * 4);
                buf = buf.subarray(req.length);
                seq++;
                const op = req[0];
                const xError = (code: number) => {
                    const err = Buffer.alloc(32);
                    err[1] = code;
                    err.writeUInt16LE(seq, 2);
                    err[10] = op;
                    sock.write(err);
                };
                if (op === 14) {
                    const body = Buffer.alloc(24);
                    body[1] = 24;
                    body.writeUInt32LE(req.readUInt32LE(4), 8);
                    body.writeUInt16LE(o.width, 16);
                    body.writeUInt16LE(o.height, 18);
                    reply(body);
                } else if (op === 73) {
                    const [x, y, width, height] = [req.readInt16LE(8), req.readInt16LE(10), req.readUInt16LE(12), req.readUInt16LE(14)];
                    getImages.push({ x, y, width, height, format: req[1] });
                    if (x < 0 || y < 0 || x + width > o.width || y + height > o.height) {
                        xError(8); // BadMatch
                        continue;
                    }
                    const px = Buffer.alloc(width * height * 4);
                    for (let j = 0; j < height; j++)
                        for (let i = 0; i < width; i++) {
                            const [r, g, b] = o.black ? [(x + i) % 9, (y + j) % 9, 4] : pixel(x + i, y + j);
                            px.set([(b + (o.shift ?? 0)) & 255, g, r, 0], (j * width + i) * 4);
                        }
                    const body = Buffer.alloc(8);
                    body[1] = 24;
                    reply(body, px);
                } else if (op === 98) {
                    const name = req.toString('latin1', 8, 8 + req.readUInt16LE(4));
                    const body = Buffer.alloc(12);
                    if (name === 'RANDR' && o.randr) {
                        body[8] = 1;
                        body[9] = 140;
                    } else if (name === 'XWAYLAND' && o.xwayland) {
                        body[8] = 1;
                        body[9] = 141;
                    }
                    reply(body);
                } else if (op === 140 && req[1] === 0) {
                    const body = Buffer.alloc(16);
                    body.writeUInt32LE(1, 8);
                    body.writeUInt32LE(6, 12);
                    reply(body);
                } else if (op === 140 && req[1] === 42) {
                    const ms = o.monitors ?? [];
                    const body = Buffer.alloc(20);
                    body.writeUInt32LE(ms.length, 12);
                    body.writeUInt32LE(ms.length, 16);
                    const extra = Buffer.alloc(ms.length * 28);
                    ms.forEach((m, i) => {
                        const at = i * 28;
                        extra.writeUInt32LE(300 + i, at);
                        extra[at + 4] = m.primary ? 1 : 0;
                        extra.writeUInt16LE(1, at + 6);
                        extra.writeInt16LE(m.x, at + 8);
                        extra.writeInt16LE(m.y, at + 10);
                        extra.writeUInt16LE(m.width, at + 12);
                        extra.writeUInt16LE(m.height, at + 14);
                        extra.writeUInt32LE(0x50 + i, at + 24);
                    });
                    reply(body, extra);
                } else if (op === 17) {
                    const name = Buffer.from(atoms.get(req.readUInt32LE(4)) ?? '');
                    const body = Buffer.alloc(10);
                    body.writeUInt16LE(name.length, 8);
                    reply(body, Buffer.concat([name, Buffer.alloc(pad4(name.length))]));
                } else {
                    xError(1); // BadRequest
                }
            }
        });
    });
    return { server, getImages };
}

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'x11-grab-'));
const servers: net.Server[] = [];

/** Stops every fake server started so far (a test's afterEach). */
export function closeFakeXServers(): void {
    for (const s of servers.splice(0)) s.close();
}

/**
 * A fake X server on a unix socket, and the options that reach it the way
 * openX11Grabber does a real one (display :7 on host "box", its cookie in
 * an Xauthority file).
 */
export async function serve(o: FakeOptions) {
    const fake = fakeXServer(o);
    const sock = path.join(dir, `X${servers.length}-${Math.random().toString(36).slice(2)}`);
    await new Promise<void>(resolve => fake.server.listen(sock, resolve));
    servers.push(fake.server);
    const auth = path.join(dir, `auth-${Math.random().toString(36).slice(2)}`);
    fs.writeFileSync(
        auth,
        Buffer.concat([xauthEntry(256, 'otherhost', '0', 'MIT-MAGIC-COOKIE-1', Buffer.alloc(16, 1)), xauthEntry(256, 'box', '7', 'MIT-MAGIC-COOKIE-1', COOKIE)])
    );
    const connect = (_d: XDisplayName) =>
        new Promise<net.Socket>((resolve, reject) => {
            const s = net.connect({ path: sock });
            s.once('connect', () => resolve(s));
            s.once('error', reject);
        });
    return { ...fake, opts: { display: ':7', xauthority: auth, hostname: 'box', connect } };
}
