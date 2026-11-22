import { describe, expect, it } from 'vitest';
import { webviewHost } from './webviewSupport';

describe('webviewHost', () => {
    it('is Electron only with the preload’s own ipcRenderer', () => {
        expect(webviewHost({ ipcRenderer: {} })).toBe('electron');
    });

    it('is the web UI without any ipcRenderer', () => {
        expect(webviewHost({})).toBe('web');
        expect(webviewHost(undefined)).toBe('web');
    });

    // Discord: _hyvex_a — a remote computer's window over the relay has the
    // shim's ipcRenderer, and <webview> drew nothing there.
    it('is the remote-computer window when the shim supplied ipcRenderer', () => {
        expect(webviewHost({ ipcRenderer: {}, __almaIOSShimInstalled: true })).toBe('remote-window');
    });
});
