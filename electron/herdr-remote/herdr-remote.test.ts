import { describe, expect, it, vi } from 'vitest';

vi.mock('../network', () => ({ getProxyNodeAgent: () => undefined }));

const { HERDR_REMOTE_PREFIX, herdrRemoteToken, parseRemotePath } = await import('./index');
const { lanTunnelUrl, parseLanCandidates } = await import('./tunnel');

const host = '0123456789abcdef';
const at = (rest: string, token = herdrRemoteToken()) => `${HERDR_REMOTE_PREFIX}${token}/${host}${rest}`;

describe('parseRemotePath', () => {
    it("passes herdr's own paths", () => {
        expect(parseRemotePath(at('/api/herdr/rpc'))).toEqual({ host, rest: '/api/herdr/rpc' });
        expect(parseRemotePath(at('/api/herdr/chat?pane=a&limit=5'))).toEqual({ host, rest: '/api/herdr/chat?pane=a&limit=5' });
        expect(parseRemotePath(at('/ws/herdr'))?.rest).toBe('/ws/herdr');
        expect(parseRemotePath(at('/ws/herdr/screen?pane=x'))?.rest).toBe('/ws/herdr/screen?pane=x');
        expect(parseRemotePath(at('/ws/screen?display=2'))?.rest).toBe('/ws/screen?display=2');
    });

    it('refuses a wrong token', () => {
        expect(parseRemotePath(at('/api/herdr/rpc', 'x'.repeat(herdrRemoteToken().length)))).toBeNull();
        expect(parseRemotePath(at('/api/herdr/rpc', 'short'))).toBeNull();
    });

    it("refuses anything outside herdr's paths", () => {
        expect(parseRemotePath(at('/api/settings'))).toBeNull();
        expect(parseRemotePath(at('/ws/screens'))).toBeNull();
        expect(parseRemotePath(at('/api/herdr/../settings'))).toBeNull();
        expect(parseRemotePath(at('/api/herdr/%2e%2e/settings'))).toBeNull();
        expect(parseRemotePath(at('/api/herdr/%E0%A4%A'))).toBeNull();
        expect(parseRemotePath(at('/ws/threads'))).toBeNull();
        expect(parseRemotePath(`${HERDR_REMOTE_PREFIX}${herdrRemoteToken()}/NOTAHOST/api/herdr/rpc`)).toBeNull();
    });
});

describe('LAN candidates', () => {
    it('keeps only a valid port and named hosts', () => {
        expect(parseLanCandidates({ port: 23002, hosts: ['192.168.1.5', '', 3, 'mac.local'] })).toEqual({ port: 23002, hosts: ['192.168.1.5', 'mac.local'] });
        expect(parseLanCandidates({ port: 0, hosts: ['a'] })).toBeNull();
        expect(parseLanCandidates({ port: 80, hosts: [] })).toBeNull();
        expect(parseLanCandidates(null)).toBeNull();
    });

    it('brackets an IPv6 address', () => {
        expect(lanTunnelUrl('fe80::1', 8)).toBe('ws://[fe80::1]:8/__alma_e2e__');
        expect(lanTunnelUrl('10.0.0.2', 8)).toBe('ws://10.0.0.2:8/__alma_e2e__');
    });
});
