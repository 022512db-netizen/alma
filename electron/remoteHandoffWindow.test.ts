import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BrowserWindowConstructorOptions } from 'electron';

const mock = vi.hoisted(() => {
    const windows: MockBrowserWindow[] = [];
    class MockBrowserWindow {
        callbacks = new Map<string, () => void>();
        handlers = new Map<string, (request: Request) => Promise<Response>>();
        webContents = {
            setWindowOpenHandler: vi.fn<(handler: () => { action: string }) => void>(),
            on: vi.fn<(name: string, handler: (event: { preventDefault(): void }) => void) => void>(),
            session: {
                protocol: {
                    handle: vi.fn((scheme: string, handler: (r: Request) => Promise<Response>) => this.handlers.set(scheme, handler)),
                    unhandle: vi.fn((scheme: string) => this.handlers.delete(scheme)),
                },
                clearStorageData: vi.fn(async () => {}),
                clearCache: vi.fn(async () => {}),
            },
        };
        loadFile = vi.fn(async (_filename: string, _options: { hash: string }) => {});
        loadURL = vi.fn(async (_url: string) => {});
        show = vi.fn();
        isDestroyed = () => false;
        close = () => this.callbacks.get('closed')?.();
        constructor(public options: BrowserWindowConstructorOptions) {
            windows.push(this);
        }
        once(name: string, fn: () => void) {
            this.callbacks.set(name, fn);
        }
    }
    return {
        windows,
        BrowserWindow: MockBrowserWindow,
        fetch: vi.fn(async () => new Response('encrypted host bytes')),
        close: vi.fn(),
        netFetch: vi.fn(async (_request: Request, _options: { bypassCustomProtocolHandlers: boolean }) => new Response('external bytes')),
    };
});
vi.mock('electron', () => ({ net: { fetch: mock.netFetch }, BrowserWindow: mock.BrowserWindow }));
vi.mock('../src/lib/relayE2E/client', () => ({
    RelayE2EClient: class {
        fetch = mock.fetch;
        close = mock.close;
    },
}));
import { openRemoteHandoffWindow } from './remoteHandoffWindow';

describe('private desktop handoff window', () => {
    const link = `alma://connect?${new URLSearchParams({ u: 'https://relay.test', k: 'A'.repeat(43), e2e: '1' })}`;
    beforeEach(() => {
        mock.windows.length = 0;
        vi.clearAllMocks();
    });
    it('has no preload or office IPC, rejects navigation and discards the entire temporary session', async () => {
        await openRemoteHandoffWindow(link, '/renderer');
        const w = mock.windows[0];
        expect(w.options.webPreferences).toMatchObject({ sandbox: true, contextIsolation: true, nodeIntegration: false, webviewTag: false });
        expect(w.options.webPreferences?.preload).toBeUndefined();
        expect(w.options.webPreferences?.partition).not.toMatch(/^persist:/);
        expect(w.webContents.setWindowOpenHandler.mock.calls[0][0]()).toEqual({ action: 'deny' });
        const preventDefault = vi.fn();
        w.webContents.on.mock.calls[0][1]({ preventDefault });
        expect(preventDefault).toHaveBeenCalledOnce();
        expect(w.loadFile.mock.calls[0][0]).toBe('/renderer/connected.html');
        expect(w.loadFile.mock.calls[0][1].hash).toContain('connect?');
        w.close();
        await Promise.resolve();
        expect(mock.close).toHaveBeenCalledOnce();
        expect(w.handlers.size).toBe(0);
        expect(w.webContents.session.clearStorageData).toHaveBeenCalledOnce();
        expect(w.webContents.session.clearCache).toHaveBeenCalledOnce();
    });
    it.each(['https://alma-e2e.local/api/file?path=x', 'http://localhost:23001/api/file', 'http://127.0.0.1:9/api/file', 'http://[::1]:9/api/file'])(
        'native media requests never read the office backend: %s',
        async url => {
            await openRemoteHandoffWindow(link, '/renderer');
            const request = new Request(url);
            const response = await mock.windows[0].handlers.get(new URL(url).protocol.slice(0, -1))!(request);
            expect(await response.text()).toBe('encrypted host bytes');
            expect(mock.netFetch).not.toHaveBeenCalled();
        }
    );
    it('uses normal network for external resources, and rejects an unencrypted pairing before creating a window', async () => {
        await expect(openRemoteHandoffWindow(link.replace('e2e=1', 'e2e=0'), '/renderer')).rejects.toThrow('encrypted');
        expect(mock.windows).toHaveLength(0);
        await openRemoteHandoffWindow(link, '/renderer');
        const request = new Request('https://example.test/image.png');
        await mock.windows[0].handlers.get('https')!(request);
        expect(mock.netFetch).toHaveBeenCalledWith(request, { bypassCustomProtocolHandlers: true });
        expect(mock.fetch).not.toHaveBeenCalled();
    });
    it('blocks non-API loopback requests rather than reading services on the office machine', async () => {
        await openRemoteHandoffWindow(link, '/renderer');
        const response = await mock.windows[0].handlers.get('http')!(new Request('http://127.0.0.1:9/private'));
        expect(response.status).toBe(403);
        expect(mock.netFetch).not.toHaveBeenCalled();
    });
});
