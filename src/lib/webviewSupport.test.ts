import { describe, expect, it } from 'vitest';
import { remoteNetworkLink, webviewHost } from './webviewSupport';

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

// Discord: _hyvex_a — the native window opens this link through the remote
// computer (ho_remote_net_test.go TestHoNetTarget reads the same shape).
describe('remoteNetworkLink', () => {
    it('carries the page in ?u= on the reserved host', () => {
        const link = new URL(remoteNetworkLink('http://192.168.1.10:5000/a?b=c#d'));
        expect(link.protocol).toBe('https:');
        expect(link.host).toBe('remote-network.alma.invalid');
        expect(link.searchParams.get('u')).toBe('http://192.168.1.10:5000/a?b=c#d');
    });
});
