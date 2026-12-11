import { beforeEach, describe, expect, it, vi } from 'vitest';

const resolveProxy = vi.fn<(url: string) => Promise<string>>();
vi.mock('./headless/electron-shim', () => ({ app: { getPath: () => '/tmp', isReady: () => true }, session: { defaultSession: { resolveProxy: (url: string) => resolveProxy(url) } } }));
vi.mock('./database-sqlite', () => ({ databaseService: { getSettings: () => null } }));

const { resolveSystemProxyFor, useGoSystemProxy } = await import('./network');

describe('resolveSystemProxyFor (go-bridge turns B10)', () => {
    beforeEach(() => resolveProxy.mockReset());

    it('asks Chromium for the origin, parses the PAC answer and caches it per host', async () => {
        resolveProxy.mockResolvedValue('PROXY 127.0.0.1:7890; DIRECT');
        expect(await resolveSystemProxyFor('https://api.b10-cache.example/v1/chat?x=1')).toBe('http://127.0.0.1:7890');
        expect(await resolveSystemProxyFor('https://api.b10-cache.example/other')).toBe('http://127.0.0.1:7890');
        expect(resolveProxy.mock.calls).toEqual([['https://api.b10-cache.example']]);
    });

    it('goes direct for DIRECT, loopback and unparseable targets', async () => {
        resolveProxy.mockResolvedValue('DIRECT');
        expect(await resolveSystemProxyFor('https://api.b10-direct.example/')).toBeNull();
        expect(await resolveSystemProxyFor('http://127.0.0.1:1234/v1')).toBeNull();
        expect(await resolveSystemProxyFor('not a url')).toBeNull();
        expect(resolveProxy).toHaveBeenCalledTimes(1);
    });

    it('maps SOCKS answers and treats a lookup failure as direct', async () => {
        resolveProxy.mockResolvedValueOnce('SOCKS5 10.0.0.1:1080');
        expect(await resolveSystemProxyFor('https://api.b10-socks.example/')).toBe('socks5://10.0.0.1:1080');
        resolveProxy.mockRejectedValueOnce(new Error('boom'));
        expect(await resolveSystemProxyFor('https://api.b10-fail.example/')).toBeNull();
    });

    it('asks the Go server instead when it answers for the OS settings (G359)', async () => {
        const go = vi.fn(async (target: string) => (target.includes('g359-direct') ? null : 'http://127.0.0.1:7890'));
        useGoSystemProxy(go);
        try {
            expect(await resolveSystemProxyFor('https://api.g359.example/v1')).toBe('http://127.0.0.1:7890');
            expect(await resolveSystemProxyFor('https://api.g359-direct.example/')).toBeNull();
            expect(await resolveSystemProxyFor('http://localhost:23001/x')).toBeNull();
            expect(go.mock.calls).toEqual([['https://api.g359.example'], ['https://api.g359-direct.example']]);
            go.mockRejectedValueOnce(new Error('go down'));
            expect(await resolveSystemProxyFor('https://api.g359-fail.example/')).toBeNull();
            expect(resolveProxy).not.toHaveBeenCalled();
        } finally {
            useGoSystemProxy(null);
        }
    });
});
