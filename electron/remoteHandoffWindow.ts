import { BrowserWindow, net } from 'electron';
import { WebSocket } from 'ws';
import { RelayE2EClient } from '../src/lib/relayE2E/client';
import { randomUUID } from 'node:crypto';
import { parseRemoteHandoffPairing, remoteHandoffHash } from '../src/lib/remoteHandoff';

export async function openRemoteHandoffWindow(link: string, rendererDirectory: string, devURL?: string, label?: string): Promise<BrowserWindow> {
    const pairing = parseRemoteHandoffPairing(link);
    if (!pairing) throw new Error('Use an end-to-end encrypted Alma pairing link from your own host (Remote Access settings).');
    const target = new BrowserWindow({
        width: 1280,
        height: 860,
        minWidth: 800,
        minHeight: 600,
        title: label ? `Alma — ${label}` : 'Alma — Project handoff',
        autoHideMenuBar: true,
        show: false,
        // No persist: prefix, preload, Node or office-computer IPC. Closing
        // the window discards its credentials/cache, not the host's work.
        webPreferences: { partition: `alma-handoff-${randomUUID()}`, sandbox: true, contextIsolation: true, nodeIntegration: false, webviewTag: false },
    });
    target.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
    // A remembered host's window is titled with its name, not the page's generic title.
    if (label) target.on('page-title-updated', event => event.preventDefault());
    target.webContents.on('will-navigate', event => event.preventDefault());
    target.once('ready-to-show', () => {
        if (!target.isDestroyed()) target.show();
    });
    const privateSession = target.webContents.session;
    const mediaClient = new RelayE2EClient({
        serverUrl: pairing.relayOrigin,
        code: pairing.code,
        WebSocketImpl: WebSocket as unknown as NonNullable<ConstructorParameters<typeof RelayE2EClient>[0]['WebSocketImpl']>,
    });
    // <img>, audio, PDF iframes and downloads do not call window.fetch.
    // Intercept their native requests too, including host-produced loopback
    // API URLs. This partition must NEVER read the office PC's local backend.
    for (const scheme of ['http', 'https']) {
        privateSession.protocol.handle(scheme, async request => {
            const url = new URL(request.url);
            if (url.hostname === 'alma-e2e.local' || (['localhost', '127.0.0.1', '[::1]'].includes(url.hostname) && url.pathname.startsWith('/api/'))) {
                const body = ['GET', 'HEAD'].includes(request.method) ? undefined : await request.arrayBuffer();
                return mediaClient.fetch(url.pathname + url.search, { method: request.method, headers: request.headers, body, signal: request.signal });
            }
            if (['localhost', '127.0.0.1', '[::1]'].includes(url.hostname))
                return new Response('Local-machine access is unavailable in a remote handoff session', { status: 403 });
            return net.fetch(request, { bypassCustomProtocolHandlers: true });
        });
    }
    target.once('closed', () => {
        mediaClient.close();
        for (const scheme of ['http', 'https']) privateSession.protocol.unhandle(scheme);
        void Promise.all([privateSession.clearStorageData(), privateSession.clearCache()]).catch(() => {});
    });
    try {
        const hash = remoteHandoffHash(pairing);
        if (devURL) {
            const url = new URL('connected.html', devURL.endsWith('/') ? devURL : `${devURL}/`);
            url.hash = hash;
            await target.loadURL(url.href);
        } else {
            await target.loadFile(`${rendererDirectory}/connected.html`, { hash });
        }
        return target;
    } catch (error) {
        if (!target.isDestroyed()) target.close();
        throw error;
    }
}
