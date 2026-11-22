// Where the sidebar browser's <webview> can draw a page. It is Electron's
// element, and only its own preload exposes the real window.ipcRenderer.
// The alma-server web UI has no ipcRenderer at all; the remote-computer
// window (connected.html, the electron shim over the relay) has a shimmed
// one, but its page is an ordinary web page with no <webview> either — the
// tag painted nothing there and every site looked unreachable.
export type WebviewHost = 'electron' | 'web' | 'remote-window';

export function webviewHost(w: unknown = typeof window !== 'undefined' ? window : undefined): WebviewHost {
    const win = w as { ipcRenderer?: unknown; __almaIOSShimInstalled?: boolean } | undefined;
    if (!win?.ipcRenderer) return 'web';
    if (win.__almaIOSShimInstalled) return 'remote-window';
    return 'electron';
}
