import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

// The headless server (the native app's sidecar): the shim's desktopCapturer
// makes no thumbnails, so X11 shots come from the native app's capture host.
const { display, getSources } = vi.hoisted(() => ({
    display: { id: 0, label: '', bounds: { x: 0, y: 0, width: 1920, height: 1080 }, scaleFactor: 1 },
    getSources: vi.fn(async (_opts: unknown) => [] as unknown[]),
}));
vi.mock('./headless/electron-shim', () => ({
    app: {},
    nativeImage: {},
    desktopCapturer: { getSources },
    screen: { getAllDisplays: () => [display], getPrimaryDisplay: () => display },
}));

const { registerCaptureNativeHost, dropCaptureNativeHost, waitForNativeHost, NativeScreenError } = await import('./window-capture-native-host');
const { openLinuxScreen } = await import('./screen-linux');

const TOKEN = 'test-token-0123456789';
const JPEG = Buffer.from([0xff, 0xd8, 0xff, 0xd9]);

let reply: (path: string) => { status?: number; headers?: Record<string, string>; body: string | Buffer } = () => ({ body: '{}' });
const seen: { path: string; body: Record<string, unknown>; token?: string }[] = [];
let server: http.Server;
let url = '';
const env = { ...process.env };

beforeAll(async () => {
    server = http.createServer((req, res) => {
        let raw = '';
        req.on('data', c => (raw += c));
        req.on('end', () => {
            const path = req.url || '';
            if (path !== '/keep-awake') seen.push({ path, body: raw ? JSON.parse(raw) : {}, token: req.headers['x-alma-capture-token'] as string | undefined });
            const r = path === '/keep-awake' ? { body: '{}' } : reply(path);
            res.writeHead(r.status ?? 200, { 'Content-Type': 'application/json', ...r.headers });
            res.end(r.body);
        });
    });
    await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
    url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});

afterAll(async () => {
    await new Promise(resolve => server.close(resolve));
});

beforeEach(() => {
    seen.length = 0;
    getSources.mockClear();
    process.env.DISPLAY = ':10';
    delete process.env.WAYLAND_DISPLAY;
    process.env.ALMA_HEADLESS = '1';
});

afterEach(() => {
    dropCaptureNativeHost(url, TOKEN);
    vi.useRealTimers();
    for (const k of ['DISPLAY', 'WAYLAND_DISPLAY', 'ALMA_HEADLESS', 'XAUTHORITY'] as const) {
        if (env[k] === undefined) delete process.env[k];
        else process.env[k] = env[k];
    }
});

const open = async () => {
    const s = await openLinuxScreen();
    if ('problem' in s) throw new Error(s.problem);
    return s;
};

describe('Linux X11 screen, headless', () => {
    it("shoots through the native app's capture host, pointer only when asked", async () => {
        expect(registerCaptureNativeHost(url, TOKEN)).toBeNull();
        reply = () => ({ headers: { 'Content-Type': 'image/jpeg', 'X-Width': '1280', 'X-Height': '720' }, body: JPEG });
        const s = await open();
        expect(s.honorsCursor).toBe(true);
        await expect(s.shot({ maxWidth: 1280, quality: 0.55, displayId: 0 })).resolves.toEqual({ data: JPEG.toString('base64'), width: 1280, height: 720 });
        await s.shot({ maxWidth: 1920, quality: 0.6, cursor: false });
        expect(seen).toEqual([
            { path: '/screen/shot', body: { maxWidth: 1280, quality: 0.55, displayId: 0, cursor: true }, token: TOKEN },
            { path: '/screen/shot', body: { maxWidth: 1920, quality: 0.6, cursor: false }, token: TOKEN },
        ]);
        expect(getSources).not.toHaveBeenCalled();
        await expect(s.displays?.()).resolves.toEqual([{ id: 0, name: 'Display 1', width: 1920, height: 1080, scale: 1, primary: true }]);
    });

    it("says what the app said when the grab fails, and to update an app that can't grab", async () => {
        expect(registerCaptureNativeHost(url, TOKEN)).toBeNull();
        const s = await open();
        reply = () => ({ status: 500, body: JSON.stringify({ error: "can't open the X display :10" }) });
        await expect(s.shot({ maxWidth: 1280, quality: 0.55 })).rejects.toThrow("can't open the X display :10");
        reply = () => ({ status: 404, body: '404 page not found' });
        const e = await s.shot({ maxWidth: 1280, quality: 0.55 }).catch(e => e);
        expect(e).toBeInstanceOf(NativeScreenError);
        expect(e.message).toBe('Update the Alma app on this computer to stream and control its screen');
    });

    it('waits for the host the server is handed once it is up', async () => {
        const opening = openLinuxScreen();
        setTimeout(() => registerCaptureNativeHost(url, TOKEN), 250);
        const s = await opening;
        expect('problem' in s).toBe(false);
    });

    it('asks for the app when there is none', async () => {
        vi.useFakeTimers();
        const opening = openLinuxScreen();
        await vi.advanceTimersByTimeAsync(5_100);
        await expect(opening).resolves.toEqual({ problem: 'Open the Alma app on this computer to stream and control its screen' });
        expect(await waitForNativeHost(0)).toBe(false);
    });

    // A server started outside the desktop (a service, ssh, tmux) has no
    // DISPLAY of its own (X: @shenggxhz); the app reports the session it is in.
    const nothingHere = { uid: 1000, home: '/home/u', run: async () => null, exists: () => false, readdir: () => [], ownerUid: () => null, environs: () => [] };

    it('takes the session the native app reports when the server has no display', async () => {
        delete process.env.DISPLAY;
        expect(registerCaptureNativeHost(url, TOKEN, { DISPLAY: ':10', XAUTHORITY: '/home/u/.Xauthority' })).toBeNull();
        const s = await openLinuxScreen({ sessionProbe: nothingHere });
        expect('problem' in s).toBe(false);
        expect(process.env.DISPLAY).toBe(':10');
        expect(process.env.XAUTHORITY).toBe('/home/u/.Xauthority');
    });

    it('says to log in to the desktop when this user has no session at all', async () => {
        delete process.env.DISPLAY;
        const s = await openLinuxScreen({ sessionProbe: nothingHere });
        expect(s).toEqual({ problem: expect.stringMatching(/^No graphical session for .*Log in to the desktop on this computer \(a virtual desktop such as xrdp or VNC works too\) and open the Alma app there$/) });
        expect(process.env.DISPLAY).toBeUndefined();
        expect(process.env.XAUTHORITY).toBe(env.XAUTHORITY);
    });

    it("keeps Electron's own grab in the Electron app", async () => {
        delete process.env.ALMA_HEADLESS;
        expect(registerCaptureNativeHost(url, TOKEN)).toBeNull();
        const s = await open();
        expect(s.honorsCursor).toBeUndefined();
        await expect(s.shot({ maxWidth: 1280, quality: 0.55 })).rejects.toThrow('No screen to capture');
        expect(getSources).toHaveBeenCalledWith({ types: ['screen'], thumbnailSize: { width: 1280, height: 720 } });
        expect(seen).toEqual([]);
    });
});
