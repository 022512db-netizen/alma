import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

// The headless server (the native app's sidecar): the shim's desktopCapturer
// makes no thumbnails, so X11 shots come from the native app's capture host.
const { display, getSources, openX11Grabber, openPortalScreen } = vi.hoisted(() => ({
    display: { id: 0, label: '', bounds: { x: 0, y: 0, width: 1920, height: 1080 }, scaleFactor: 1 },
    getSources: vi.fn(async (_opts: unknown) => [] as unknown[]),
    openX11Grabber: vi.fn(),
    openPortalScreen: vi.fn(),
}));
vi.mock('./headless/electron-shim', () => ({
    app: {},
    nativeImage: {},
    desktopCapturer: { getSources },
    screen: { getAllDisplays: () => [display], getPrimaryDisplay: () => display },
}));

// With no app there, the server grabs the X display itself (x11-grab.ts).
vi.mock('./x11-grab', () => ({ openX11Grabber }));
// GNOME/KDE on Wayland: the screen comes through the portal.
vi.mock('./screen-portal', () => ({ openPortalScreen }));
vi.mock('./wayland-pointer', () => ({
    connectVirtualPointer: vi.fn(async () => {
        throw new Error('no wlr virtual pointer');
    }),
    waylandGlobals: vi.fn(async () => []),
}));

const { registerCaptureNativeHost, dropCaptureNativeHost, waitForNativeHost, NativeScreenError } = await import('./window-capture-native-host');
const { openLinuxScreen, openX11Screen, x11Displays, x11BlackMessage, xwaylandMessage, LINUX_LOCKED_MESSAGE } = await import('./screen-linux');

/** A stand-in for the X connection: two monitors side by side. */
function fakeGrabber(
    monitors = [
        { name: 'DP-1', x: 0, y: 0, width: 2560, height: 1440, primary: false },
        { name: 'HDMI-1', x: 2560, y: 0, width: 1920, height: 1080, primary: true },
    ]
) {
    const g = {
        width: 4480,
        height: 1440,
        closed: false,
        xwayland: false,
        describe: () => 'Fake 1, 4480x1440, depth 24, 32 bpp LE, masks ff0000/ff00/ff',
        monitors: vi.fn(async () => monitors),
        grab: vi.fn(),
        shot: vi.fn(async (a: { maxWidth: number; quality: number; rect?: unknown }) => ({ data: 'AAAA', width: a.maxWidth, height: 1, black: false })),
        close: vi.fn(() => {
            g.closed = true;
        }),
    };
    return g;
}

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
    openX11Grabber.mockReset();
    process.env.DISPLAY = ':10';
    delete process.env.WAYLAND_DISPLAY;
    process.env.ALMA_HEADLESS = '1';
});

afterEach(() => {
    dropCaptureNativeHost(url, TOKEN);
    vi.useRealTimers();
    for (const k of ['DISPLAY', 'WAYLAND_DISPLAY', 'ALMA_HEADLESS', 'XAUTHORITY', 'XDG_RUNTIME_DIR', 'DBUS_SESSION_BUS_ADDRESS'] as const) {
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
    const nothingHere = {
        uid: 1000,
        home: '/home/u',
        run: async () => null,
        exists: (_p: string) => false,
        readdir: (_p: string): string[] => [],
        ownerUid: () => null,
        environs: (): Record<string, string>[] => [],
    };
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

    // alma-server on its own on a GNOME/Xorg desktop (X: @shenggxhz): no app
    // to grab the screen, so the server does it itself.
    it('grabs the X display itself when no app comes', async () => {
        vi.useFakeTimers();
        const g = fakeGrabber();
        openX11Grabber.mockResolvedValue(g);
        const opening = openLinuxScreen();
        await vi.advanceTimersByTimeAsync(1_000);
        expect(openX11Grabber).not.toHaveBeenCalled();
        await vi.advanceTimersByTimeAsync(1_100);
        const s = await opening;
        if ('problem' in s) throw new Error(s.problem);
        expect(await waitForNativeHost(0)).toBe(false);
        vi.useRealTimers();
        expect(s.honorsCursor).toBe(true);
        await expect(s.displays?.()).resolves.toEqual([
            { id: 0, name: 'DP-1', width: 2560, height: 1440, scale: 1, primary: false },
            { id: 1, name: 'HDMI-1', width: 1920, height: 1080, scale: 1, primary: true },
        ]);
        await expect(s.shot({ maxWidth: 1280, quality: 0.6, displayId: 1 })).resolves.toEqual({ data: 'AAAA', width: 1280, height: 1 });
        await s.shot({ maxWidth: 1000, quality: 0.5 });
        expect(g.shot.mock.calls.map(c => c[0])).toEqual([
            { maxWidth: 1280, quality: 0.6, rect: { x: 2560, y: 0, width: 1920, height: 1080 } },
            { maxWidth: 1000, quality: 0.5, rect: { x: 2560, y: 0, width: 1920, height: 1080 } },
        ]);
        expect(seen).toEqual([]);
        s.close();
        expect(g.close).toHaveBeenCalled();
    });

    it("says why when the X display can't be grabbed", async () => {
        openX11Grabber.mockRejectedValue(new Error('Authorization required, but no authorization protocol specified'));
        await expect(openX11Screen(openX11Grabber, async () => false)).resolves.toEqual({
            problem: "Can't capture the X display :10: Authorization required, but no authorization protocol specified",
        });
    });

    it('opens the X connection again after it dropped, and keeps the lock screen out', async () => {
        // The lock path taps Shift through xdotool: on no display that exists.
        process.env.DISPLAY = ':987';
        const first = fakeGrabber();
        const second = fakeGrabber();
        let locked = false;
        const opener = vi.fn().mockResolvedValueOnce(first).mockResolvedValueOnce(second);
        const s = await openX11Screen(opener, async () => locked);
        if ('problem' in s) throw new Error(s.problem);
        await s.shot({ maxWidth: 800, quality: 0.5 });
        first.closed = true;
        await s.shot({ maxWidth: 800, quality: 0.5 });
        expect(opener).toHaveBeenCalledTimes(2);
        expect(second.shot).toHaveBeenCalledTimes(1);
        // Locked, and the grab gives the same nothing-new: the phone is told so.
        locked = true;
        second.shot.mockRejectedValueOnce(new Error('BadMatch'));
        await expect(s.shot({ maxWidth: 800, quality: 0.5 })).rejects.toThrow(LINUX_LOCKED_MESSAGE);
    });

    // On 0.4.2051 the phone's mirror of @shenggxhz's desktop stayed black
    // (X: @shenggxhz): a grab that is all black is never sent as the
    // screen; the phone is told why, and the display is nudged awake.
    it('never hands out an all-black grab: says why, and shows the next lit one', async () => {
        process.env.DISPLAY = ':987';
        const g = fakeGrabber();
        g.shot.mockResolvedValueOnce({ data: 'BBBB', width: 800, height: 1, black: true });
        const warn = vi.spyOn(console, 'log').mockImplementation(() => undefined);
        const s = await openX11Screen(async () => g, async () => false);
        expect(warn.mock.calls.flat().join('\n')).toContain('grabbing X display :987 directly: Fake 1, 4480x1440');
        warn.mockRestore();
        if ('problem' in s) throw new Error(s.problem);
        const err = await s.shot({ maxWidth: 800, quality: 0.5 }).catch(e => e);
        expect(err).toBeInstanceOf(Error);
        expect(err.message).toBe(x11BlackMessage(':987'));
        expect(err.code).toBe('black');
        await expect(s.shot({ maxWidth: 800, quality: 0.5 })).resolves.toEqual({ data: 'AAAA', width: 800, height: 1 });
    });

    it('a black grab behind the lock screen is the lock screen', async () => {
        process.env.DISPLAY = ':987';
        const g = fakeGrabber();
        g.shot.mockResolvedValue({ data: 'BBBB', width: 800, height: 1, black: true });
        const s = await openX11Screen(async () => g, async () => true);
        if ('problem' in s) throw new Error(s.problem);
        await expect(s.shot({ maxWidth: 800, quality: 0.5 })).rejects.toThrow(LINUX_LOCKED_MESSAGE);
    });

    // A Wayland desktop (Ubuntu's default) with the server started with
    // DISPLAY=:0 set: that is Xwayland, whose root is black but for X apps.
    const xwaylandGrabber = () => Object.assign(fakeGrabber(), { xwayland: true });

    it("says so when DISPLAY is Xwayland and the user's Wayland session can't be found", async () => {
        vi.useFakeTimers();
        process.env.DISPLAY = ':0';
        const g = xwaylandGrabber();
        openX11Grabber.mockResolvedValue(g);
        const opening = openLinuxScreen({ sessionProbe: nothingHere });
        await vi.advanceTimersByTimeAsync(2_100);
        await expect(opening).resolves.toEqual({ problem: xwaylandMessage(':0') });
        expect(g.close).toHaveBeenCalled();
        expect(process.env.WAYLAND_DISPLAY).toBeUndefined();
    });

    it("shares the Wayland desktop through the portal when DISPLAY is Xwayland", async () => {
        vi.useFakeTimers();
        process.env.DISPLAY = ':0';
        delete process.env.XDG_RUNTIME_DIR;
        delete process.env.DBUS_SESSION_BUS_ADDRESS;
        openX11Grabber.mockResolvedValue(xwaylandGrabber());
        const portal = { shot: vi.fn(async () => ({ data: 'CCCC', width: 10, height: 10 })), input: vi.fn(), close: vi.fn(), wake: vi.fn() };
        openPortalScreen.mockResolvedValue(portal);
        const files = new Set(['/run/user/1000', '/run/user/1000/wayland-0', '/run/user/1000/bus']);
        const probe = {
            ...nothingHere,
            exists: (p: string) => files.has(p),
            readdir: (p: string) => (p === '/run/user/1000' ? ['bus', 'wayland-0'] : []),
        };
        const opening = openLinuxScreen({ sessionProbe: probe });
        await vi.advanceTimersByTimeAsync(2_100);
        const s = await opening;
        if ('problem' in s) throw new Error(s.problem);
        expect(openPortalScreen).toHaveBeenCalledTimes(1);
        expect(process.env.WAYLAND_DISPLAY).toBe('wayland-0');
        expect(process.env.XDG_RUNTIME_DIR).toBe('/run/user/1000');
        expect(process.env.DBUS_SESSION_BUS_ADDRESS).toBe('unix:path=/run/user/1000/bus');
        s.close();
    });

    it('offers the whole root as one display where RandR has no monitors', () => {
        expect(x11Displays([], { width: 1600, height: 900 })).toEqual([
            { id: 0, name: 'Display 1', x: 0, y: 0, width: 1600, height: 900, scale: 1, primary: true },
        ]);
        const rdp = { name: 'rdp0', x: 0, y: 0, width: 1280, height: 800, primary: false };
        expect(x11Displays([rdp], { width: 1280, height: 800 })[0]).toMatchObject({ name: 'rdp0', primary: true });
    });

    // A server started outside the desktop (a service, ssh, tmux) has no
    // DISPLAY of its own (X: @shenggxhz); the app reports the session it is in.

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
