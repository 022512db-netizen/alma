import http from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', () => ({ app: {}, desktopCapturer: {}, nativeImage: {}, screen: { getAllDisplays: () => [], getPrimaryDisplay: () => undefined } }));

const { registerCaptureNativeHost, dropCaptureNativeHost, nativeScreenWindows, nativeScreenShotWindow, nativeScreenFocusWindow, nativeScreenCloseWindow, NativeScreenError } =
    await import('./window-capture-native-host');
const { openWindowsScreen } = await import('./screen-windows');

const TOKEN = 'test-token-0123456789';

// The native app's capture host as sl_winwindow.go answers it.
type Reply = { status?: number; headers?: Record<string, string>; body: string | Buffer };
let reply: (path: string, body: Record<string, unknown>) => Reply = () => ({ body: '{}' });
const seen: { path: string; body: Record<string, unknown>; token?: string }[] = [];
let server: http.Server;
let url = '';

beforeAll(async () => {
    server = http.createServer((req, res) => {
        let raw = '';
        req.on('data', c => (raw += c));
        req.on('end', () => {
            const body = (raw ? JSON.parse(raw) : {}) as Record<string, unknown>;
            const path = req.url || '';
            if (path !== '/keep-awake') seen.push({ path, body, token: req.headers['x-alma-capture-token'] as string | undefined });
            const r = path === '/keep-awake' ? { body: '{}' } : reply(path, body);
            res.writeHead(r.status ?? 200, { 'Content-Type': 'application/json', ...r.headers });
            res.end(r.body);
        });
    });
    await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
    url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});

afterAll(async () => {
    dropCaptureNativeHost(url, TOKEN);
    await new Promise(resolve => server.close(resolve));
});

beforeEach(() => {
    seen.length = 0;
    expect(registerCaptureNativeHost(url, TOKEN)).toBeNull();
});

const info = { app: '記事本', title: 'notes — "draft" ✓', x: -1200, y: 40, width: 800, height: 600, displayId: 65537 };
// What Go's url.PathEscape makes of the JSON.
const header = (v: unknown) => encodeURIComponent(JSON.stringify(v));

describe('native window routes', () => {
    it('lists the windows with the token, asking for icons and thumbnails', async () => {
        const row = { id: 132456, pid: 4120, app: 'Notepad', title: 'notes.txt', x: 0, y: 0, width: 800, height: 600, displayId: 65537, focused: true };
        reply = () => ({ body: JSON.stringify({ windows: [row] }) });
        await expect(nativeScreenWindows({ icons: true, thumbWidth: 400 })).resolves.toEqual([row]);
        expect(seen).toEqual([{ path: '/screen/windows', body: { icons: true, thumbWidth: 400 }, token: TOKEN }]);
    });

    it('reads a window shot and where the window is', async () => {
        reply = () => ({
            headers: { 'Content-Type': 'image/jpeg', 'X-Width': '640', 'X-Height': '480', 'X-Window': header(info) },
            body: Buffer.from([0xff, 0xd8, 0xff]),
        });
        const r = await nativeScreenShotWindow({ windowId: 132456, maxWidth: 1280, quality: 0.55, cursor: false });
        expect(r).toEqual({ data: Buffer.from([0xff, 0xd8, 0xff]).toString('base64'), width: 640, height: 480, window: info });
        expect(seen[0]).toMatchObject({ path: '/screen/shot', body: { windowId: 132456, maxWidth: 1280, quality: 0.55, cursor: false } });
    });

    it('takes a shot without X-Window (an app that predates windows) as the window gone', async () => {
        reply = () => ({ headers: { 'Content-Type': 'image/jpeg', 'X-Width': '1920', 'X-Height': '1080' }, body: Buffer.from([0xff, 0xd8]) });
        const e = await nativeScreenShotWindow({ windowId: 7, maxWidth: 1280, quality: 0.55, cursor: true }).catch(x => x);
        expect(e).toBeInstanceOf(NativeScreenError);
        expect((e as InstanceType<typeof NativeScreenError>).code).toBe('window_closed');
    });

    it("passes the app's window_closed code on", async () => {
        reply = () => ({ status: 500, body: JSON.stringify({ error: 'window_closed: the window is no longer on screen', code: 'window_closed' }) });
        const e = await nativeScreenShotWindow({ windowId: 7, maxWidth: 1280, quality: 0.55, cursor: true }).catch(x => x);
        expect((e as InstanceType<typeof NativeScreenError>).code).toBe('window_closed');
        const f = await nativeScreenFocusWindow(7).catch(x => x);
        expect((f as InstanceType<typeof NativeScreenError>).code).toBe('window_closed');
        expect(seen.at(-1)).toMatchObject({ path: '/screen/focus', body: { windowId: 7 } });
    });

    it('closes a window by its id, passing window_closed on', async () => {
        reply = () => ({ body: '{"success":true}' });
        await expect(nativeScreenCloseWindow(132456)).resolves.toBeUndefined();
        expect(seen.at(-1)).toMatchObject({ path: '/screen/close', body: { windowId: 132456 }, token: TOKEN });
        reply = () => ({ status: 500, body: JSON.stringify({ error: 'window_closed: the window is no longer on screen', code: 'window_closed' }) });
        const e = await nativeScreenCloseWindow(7).catch(x => x);
        expect((e as InstanceType<typeof NativeScreenError>).code).toBe('window_closed');
    });

    it('asks for an update when the app has no window routes', async () => {
        reply = () => ({ status: 404, body: '404 page not found' });
        await expect(nativeScreenWindows({ icons: true, thumbWidth: 400 })).rejects.toThrow(/Update the Alma app/);
    });
});

describe('openWindowsScreen', () => {
    it('offers the window picker, window shots and focus', async () => {
        const opened = await openWindowsScreen();
        if ('problem' in opened) throw new Error(opened.problem);
        expect(typeof opened.windows).toBe('function');
        expect(typeof opened.focusWindow).toBe('function');
        expect(typeof opened.closeWindow).toBe('function');
        reply = () => ({ headers: { 'Content-Type': 'image/jpeg', 'X-Width': '400', 'X-Height': '300', 'X-Window': header(info) }, body: Buffer.from([1]) });
        const r = await opened.shotWindow!({ windowId: 9, maxWidth: 1280, quality: 0.5 });
        expect(r.window).toEqual(info);
        // The cursor is in unless asked out, as the display's shots.
        expect(seen[0].body).toMatchObject({ windowId: 9, cursor: true });
    });
});
