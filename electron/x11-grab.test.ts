import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import jpegJs from 'jpeg-js';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
    downscaleRgba,
    getImageRequest,
    openX11Grabber,
    parseXauthority,
    parseXDisplay,
    pickXauthCookie,
    setupRequest,
    zpixmapToRgba,
    type XDisplayName,
} from './x11-grab';

const COOKIE = Buffer.from('00112233445566778899aabbccddeeff', 'hex');

function xauthEntry(family: number, address: string, number: string, name: string, data: Buffer): Buffer {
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
const pixel = (x: number, y: number) => [x & 255, y & 255, 0x80];

interface FakeOptions {
    width: number;
    height: number;
    cookie?: Buffer | null;
    randr?: boolean;
    monitors?: Array<{ name: string; x: number; y: number; width: number; height: number; primary?: boolean }>;
    /** Takes the connection and never answers it. */
    silent?: boolean;
}

/**
 * Just enough of an X server: setup, GetGeometry, GetImage (depth 24, 32 bpp,
 * LSBFirst; BadMatch past the root's edge), QueryExtension, RandR 1.6,
 * GetAtomName. `o.width`/`o.height` may change while connected (a resize).
 */
function fakeXServer(o: FakeOptions) {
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
                            const [r, g, b] = pixel(x + i, y + j);
                            px.set([b, g, r, 0], (j * width + i) * 4);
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

afterEach(() => {
    for (const s of servers.splice(0)) s.close();
});

async function serve(o: FakeOptions) {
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

describe('x11-grab', () => {
    it('reads display names', () => {
        expect(parseXDisplay(':0')).toEqual({ host: '', display: 0, screen: 0 });
        expect(parseXDisplay(':10.1')).toEqual({ host: '', display: 10, screen: 1 });
        expect(parseXDisplay('localhost:10.0')).toEqual({ host: 'localhost', display: 10, screen: 0 });
        expect(parseXDisplay('unix:2')).toEqual({ host: 'unix', display: 2, screen: 0 });
        expect(parseXDisplay('wayland-0')).toBeNull();
        expect(parseXDisplay(undefined)).toBeNull();
    });

    it("picks this display's cookie from an Xauthority file", () => {
        const file = Buffer.concat([
            xauthEntry(256, 'box', '1', 'MIT-MAGIC-COOKIE-1', Buffer.alloc(16, 1)),
            xauthEntry(256, 'box', '0', 'XDM-AUTHORIZATION-1', Buffer.alloc(16, 2)),
            xauthEntry(256, 'oldname', '0', 'MIT-MAGIC-COOKIE-1', Buffer.alloc(16, 3)),
            xauthEntry(256, 'box', '0', 'MIT-MAGIC-COOKIE-1', COOKIE),
        ]);
        const entries = parseXauthority(file);
        expect(entries).toHaveLength(4);
        expect(pickXauthCookie(entries, { host: '', display: 0, screen: 0 }, 'box')).toEqual(COOKIE);
        // The hostname changed since the login: the local entry still serves.
        expect(pickXauthCookie(entries, { host: '', display: 0, screen: 0 }, 'renamed')).toEqual(Buffer.alloc(16, 3));
        expect(pickXauthCookie(entries, { host: '', display: 5, screen: 0 }, 'box')).toBeNull();
        // GDM's file: one wildcard entry for any display.
        const gdm = parseXauthority(xauthEntry(65535, '', '', 'MIT-MAGIC-COOKIE-1', COOKIE));
        expect(pickXauthCookie(gdm, { host: '', display: 0, screen: 0 }, 'box')).toEqual(COOKIE);
    });

    it('encodes the setup and GetImage requests', () => {
        const s = setupRequest(COOKIE);
        expect([...s.subarray(0, 12)]).toEqual([0x6c, 0, 11, 0, 0, 0, 18, 0, 16, 0, 0, 0]);
        expect(s.toString('latin1', 12, 30)).toBe('MIT-MAGIC-COOKIE-1');
        expect(s.subarray(32, 48)).toEqual(COOKIE);
        expect(s.length).toBe(48);
        expect(setupRequest(null)).toHaveLength(12);
        expect([...getImageRequest(0x1e1, 10, 20, 300, 40)]).toEqual([73, 2, 5, 0, 0xe1, 1, 0, 0, 10, 0, 20, 0, 44, 1, 40, 0, 255, 255, 255, 255]);
    });

    it('reads 16-bit big-endian pixels and scales by averaging', () => {
        // 565: pure red, pure green, pure blue, white.
        const src = Buffer.from([0xf8, 0x00, 0x07, 0xe0, 0x00, 0x1f, 0xff, 0xff]);
        const out = Buffer.alloc(16);
        zpixmapToRgba(src, 4, 1, { bpp: 16, pad: 32, byteOrder: 'BE', visual: { redMask: 0xf800, greenMask: 0x7e0, blueMask: 0x1f } }, out);
        expect([...out]).toEqual([255, 0, 0, 255, 0, 255, 0, 255, 0, 0, 255, 255, 255, 255, 255, 255]);
        const half = downscaleRgba(Buffer.from([0, 0, 0, 255, 200, 100, 50, 255, 100, 0, 0, 255, 100, 100, 100, 255]), 2, 2, 1, 1);
        expect([...half]).toEqual([100, 50, 38, 255]);
    });

    it('authenticates with the cookie and grabs the root in strips', async () => {
        const { opts, getImages } = await serve({ width: 1200, height: 1000, cookie: COOKIE });
        const x = await openX11Grabber(opts);
        expect([x.width, x.height]).toEqual([1200, 1000]);
        const img = await x.grab();
        expect([img.width, img.height]).toEqual([1200, 1000]);
        // 4.8 MB of pixels: more than one GetImage, all ZPixmap, covering every row once.
        expect(getImages.length).toBeGreaterThan(1);
        expect(getImages.every(g => g.format === 2 && g.x === 0 && g.width === 1200)).toBe(true);
        expect(getImages.reduce((n, g) => n + g.height, 0)).toBe(1000);
        for (const [px, py] of [
            [0, 0],
            [517, 873],
            [1199, 999],
        ]) {
            const o = (py * 1200 + px) * 4;
            expect([...img.rgba.subarray(o, o + 4)]).toEqual([...pixel(px, py), 255]);
        }
        x.close();
        expect(x.closed).toBe(true);
    });

    it('cuts out a monitor and makes a JPEG no wider than asked', async () => {
        const { opts, getImages } = await serve({ width: 1000, height: 400, cookie: COOKIE });
        const x = await openX11Grabber(opts);
        const shot = await x.shot({ maxWidth: 200, quality: 0.9, rect: { x: 600, y: 100, width: 400, height: 300 } });
        expect([shot.width, shot.height]).toEqual([200, 150]);
        expect(getImages).toEqual([{ x: 600, y: 100, width: 400, height: 300, format: 2 }]);
        const img = jpegJs.decode(Buffer.from(shot.data, 'base64'), { useTArray: true });
        expect([img.width, img.height]).toEqual([200, 150]);
        // Blue is 0x80 everywhere in the fake's picture.
        expect(Math.abs(img.data[(75 * 200 + 100) * 4 + 2] - 0x80)).toBeLessThan(12);
        // Asked past the root: clamped to it.
        await x.grab({ x: 900, y: 0, width: 400, height: 400 });
        expect(getImages.at(-1)).toEqual({ x: 900, y: 0, width: 100, height: 400, format: 2 });
        x.close();
    });

    it('lists the RandR monitors by name, or none without RandR', async () => {
        const monitors = [
            { name: 'DP-1', x: 0, y: 0, width: 600, height: 400 },
            { name: 'HDMI-2', x: 600, y: 0, width: 400, height: 300, primary: true },
        ];
        const a = await serve({ width: 1000, height: 400, cookie: COOKIE, randr: true, monitors });
        const x = await openX11Grabber(a.opts);
        await expect(x.monitors()).resolves.toEqual([
            { name: 'DP-1', x: 0, y: 0, width: 600, height: 400, primary: false },
            { name: 'HDMI-2', x: 600, y: 0, width: 400, height: 300, primary: true },
        ]);
        x.close();
        const b = await serve({ width: 1000, height: 400, cookie: COOKIE });
        const y = await openX11Grabber(b.opts);
        await expect(y.monitors()).resolves.toEqual([]);
        y.close();
    });

    it("follows the root's size when it changes after connecting", async () => {
        // A monitor unplugged or the resolution lowered: the setup's size is
        // stale, and a grab of it would be BadMatch on every frame.
        const o = { width: 1000, height: 400, cookie: COOKIE };
        const { opts, getImages } = await serve(o);
        const x = await openX11Grabber(opts);
        o.width = 800;
        o.height = 300;
        const img = await x.grab();
        expect([img.width, img.height]).toEqual([800, 300]);
        expect([x.width, x.height]).toEqual([800, 300]);
        expect(getImages.every(g => g.x + g.width <= 800 && g.y + g.height <= 300)).toBe(true);
        const shot = await x.shot({ maxWidth: 400, quality: 0.8, rect: { x: 600, y: 0, width: 400, height: 400 } });
        expect([shot.width, shot.height]).toEqual([200, 300]);
        // …and it grows again.
        o.width = 1200;
        o.height = 500;
        expect([(await x.grab()).width, x.height]).toEqual([1200, 500]);
        x.close();
    });

    it('gives up on a server that never answers the connection', async () => {
        const { opts } = await serve({ width: 100, height: 100, cookie: COOKIE, silent: true });
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
        try {
            let settled: unknown = null;
            openX11Grabber(opts).then(
                () => (settled = 'opened'),
                (e: Error) => (settled = e.message)
            );
            // The socket is real: let it connect between the faked seconds.
            for (let i = 0; i < 40 && settled === null; i++) {
                await new Promise(r => setImmediate(r));
                await vi.advanceTimersByTimeAsync(500);
            }
            expect(settled).toBe('the X server did not answer the connection in time');
        } finally {
            vi.useRealTimers();
        }
    });

    it('says why the server refused, and grabs nothing once closed', async () => {
        const { opts } = await serve({ width: 100, height: 100, cookie: Buffer.alloc(16, 9) });
        await expect(openX11Grabber(opts)).rejects.toThrow('Authorization required, but no authorization protocol specified');
        const ok = await serve({ width: 100, height: 100, cookie: COOKIE });
        const x = await openX11Grabber(ok.opts);
        x.close();
        await expect(x.grab()).rejects.toThrow('closed');
    });
});
