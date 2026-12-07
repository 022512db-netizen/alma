import { describe, expect, it, vi } from 'vitest';
import { GoMobileRelayLink, parseLinkStatus } from './go-mobile-relay';

const connected = { state: 'connected', lastError: null, connectedAt: 5, activeTunnels: 1, lastPhoneActivityAt: null };

describe('GoMobileRelayLink', () => {
    it('starts stopped and mirrors what Go reports', () => {
        const link = new GoMobileRelayLink(vi.fn());
        expect(link.getStatus()).toEqual({ state: 'stopped', lastError: null, connectedAt: null, activeTunnels: 0, lastPhoneActivityAt: null });
        link.setStatus(connected);
        expect(link.getStatus()).toEqual(connected);
        link.setStatus({ state: 'bogus' });
        link.setStatus(null);
        expect(link.getStatus().state).toBe('connected');
    });

    it('applies in order and takes the status from the answer', async () => {
        const calls: unknown[] = [];
        const post = vi.fn(async (body: unknown) => {
            calls.push(body);
            return { status: { ...connected, state: 'connecting' } };
        });
        const link = new GoMobileRelayLink(post);
        const config = {
            serverUrl: 'http://relay.test',
            connectCode: 'c',
            e2eEncryption: true,
            deviceName: 'Mac',
            retiredCodes: [],
            logFile: null,
        };
        void link.apply(config);
        await link.apply(null);
        expect(calls).toEqual([
            { op: 'apply', config },
            { op: 'apply', config: null },
        ]);
        expect(link.getStatus().state).toBe('connecting');
    });

    it('rejects an apply Go did not take, and the next one still runs', async () => {
        const post = vi.fn().mockRejectedValueOnce(new Error('down')).mockResolvedValueOnce({ status: connected });
        const link = new GoMobileRelayLink(post);
        await expect(link.apply(null)).rejects.toThrow('down');
        await link.apply(null);
        expect(link.getStatus()).toEqual(connected);
    });

    it('sync asks Go to apply the stored settings, queued behind an apply (G37)', async () => {
        const calls: unknown[] = [];
        let release!: () => void;
        const gate = new Promise<void>(resolve => (release = resolve));
        const post = vi.fn(async (body: unknown) => {
            calls.push(body);
            const { op } = body as { op: string };
            if (op === 'apply') await gate;
            return { status: op === 'sync' ? connected : { ...connected, state: 'connecting' } };
        });
        const link = new GoMobileRelayLink(post);
        void link.apply(null);
        const synced = link.sync();
        await vi.waitFor(() => expect(calls).toHaveLength(1));
        await new Promise(resolve => setTimeout(resolve, 10));
        expect(calls).toEqual([{ op: 'apply', config: null }]);
        release();
        await synced;
        expect(calls).toEqual([{ op: 'apply', config: null }, { op: 'sync' }]);
        expect(link.getStatus()).toEqual(connected);
        await link.settled();
    });

    it('pushes only while connected', async () => {
        const post = vi.fn(async () => ({ status: connected }));
        const link = new GoMobileRelayLink(post);
        expect(link.push({ t: 'push', id: 'p' })).toBe(false);
        expect(post).not.toHaveBeenCalled();
        link.setStatus(connected);
        expect(link.push({ t: 'push', id: 'p' })).toBe(true);
        expect(post).toHaveBeenCalledWith({ op: 'push', frame: { t: 'push', id: 'p' } });
    });

    it('reconnect reports whether Go had a client', async () => {
        const link = new GoMobileRelayLink(vi.fn(async () => ({ ok: false, status: connected })));
        expect(await link.reconnect()).toBe(false);
        expect(link.getStatus()).toEqual(connected);
    });
});

describe('parseLinkStatus', () => {
    it('drops non-numbers', () => {
        expect(parseLinkStatus({ state: 'error', lastError: 'x', connectedAt: 'no', activeTunnels: NaN })).toEqual({
            state: 'error',
            lastError: 'x',
            connectedAt: null,
            activeTunnels: 0,
            lastPhoneActivityAt: null,
        });
    });
});
