import jpegJs from 'jpeg-js';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
    downscaleRgba,
    getImageRequest,
    openX11Grabber,
    parseXauthority,
    parseXDisplay,
    pickXauthCookie,
    rgbaIsBlack,
    setupRequest,
    zpixmapToRgba,
} from './x11-grab';
import { closeFakeXServers, COOKIE, pixel, serve, xauthEntry } from './x11-fake-server';

afterEach(closeFakeXServers);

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

    it('says what the server is, and whether it is Xwayland', async () => {
        const a = await serve({ width: 1000, height: 400, cookie: COOKIE });
        const x = await openX11Grabber(a.opts);
        expect(x.xwayland).toBe(false);
        expect(x.describe()).toBe('Fake 0, 1000x400, depth 24, 32 bpp LE, masks ff0000/ff00/ff');
        x.close();
        const b = await serve({ width: 1000, height: 400, cookie: COOKIE, xwayland: true });
        const y = await openX11Grabber(b.opts);
        expect(y.xwayland).toBe(true);
        expect(y.describe()).toContain('(Xwayland)');
        y.close();
    });

    // What @shenggxhz's phone showed (X: @shenggxhz): a root that reads back
    // black. The grab says so, so it is never sent as the screen.
    it('flags a black grab, and only a black one', async () => {
        const lit = await serve({ width: 400, height: 300, cookie: COOKIE });
        const x = await openX11Grabber(lit.opts);
        expect((await x.shot({ maxWidth: 200, quality: 0.6 })).black).toBe(false);
        x.close();
        const dark = await serve({ width: 400, height: 300, cookie: COOKIE, black: true });
        const y = await openX11Grabber(dark.opts);
        const shot = await y.shot({ maxWidth: 200, quality: 0.6 });
        expect(shot.black).toBe(true);
        expect([shot.width, shot.height]).toEqual([200, 150]);
        y.close();
        // One lit pixel (a dark desktop's text) is not black.
        const rgba = Buffer.alloc(64 * 4);
        expect(rgbaIsBlack(rgba)).toBe(true);
        rgba[37 * 4 + 1] = 90;
        expect(rgbaIsBlack(rgba)).toBe(false);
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
