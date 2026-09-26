import { describe, it, expect } from 'vitest';
import { MobilePushService, isValidDeviceToken, type MobilePushDevice, type MobilePushFrame } from './mobile-push';

const TOKEN_A = 'a'.repeat(64);
const TOKEN_B = 'b'.repeat(64);

function harness(opts: { connected?: boolean; pairingKey?: string } = {}) {
    const rows = new Map<string, MobilePushDevice>();
    const sent: MobilePushFrame[] = [];
    const store = {
        listMobilePushDevices: () => [...rows.values()],
        upsertMobilePushDevice: (d: MobilePushDevice) => void rows.set(d.token, d),
        deleteMobilePushDevice: (t: string) => void rows.delete(t),
    };
    const transport = {
        send: (frame: MobilePushFrame) => {
            if (opts.connected === false) return false;
            sent.push(frame);
            return true;
        },
        pairingKey: () => opts.pairingKey ?? null,
    };
    const service = new MobilePushService(store, transport, () => new Date('2026-09-21T10:00:00Z'));
    return { rows, sent, service };
}

describe('isValidDeviceToken', () => {
    it('accepts APNs hex tokens only', () => {
        expect(isValidDeviceToken(TOKEN_A)).toBe(true);
        expect(isValidDeviceToken('A'.repeat(64))).toBe(false);
        expect(isValidDeviceToken('abc')).toBe(false);
        expect(isValidDeviceToken(42)).toBe(false);
    });
});

describe('MobilePushService.registerDevice', () => {
    it('stores a row keyed by token and keeps createdAt on re-registration', () => {
        const { rows, service } = harness();
        const first = service.registerDevice({ token: TOKEN_A, platform: 'ios', deviceName: 'iPhone', appVersion: '1.16' });
        expect(first.environment).toBe('production');
        expect(rows.size).toBe(1);
        const again = service.registerDevice({ token: TOKEN_A, environment: 'development' });
        expect(again.createdAt).toBe(first.createdAt);
        expect(again.environment).toBe('development');
        expect(again.deviceName).toBe('iPhone');
        expect(rows.size).toBe(1);
    });

    it('rejects garbage', () => {
        const { service } = harness();
        expect(() => service.registerDevice({ token: 'nope' })).toThrow(/token/);
        expect(() => service.registerDevice({ token: TOKEN_A, platform: 'android' })).toThrow(/platform/);
    });
});

describe('MobilePushService.notify', () => {
    it('sends one notification per phone with the APNs shape the relay forwards', () => {
        const { sent, service } = harness();
        service.registerDevice({ token: TOKEN_A });
        service.registerDevice({ token: TOKEN_B, environment: 'development' });
        const frame = service.notify({ threadId: 't1', title: 'Fix the build', body: 'Done — 3 files changed.', kind: 'reply' });
        expect(frame).not.toBeNull();
        expect(sent).toHaveLength(1);
        expect(frame!.t).toBe('push');
        expect(frame!.notifications.map(n => [n.token, n.environment])).toEqual([
            [TOKEN_A, 'production'],
            [TOKEN_B, 'development'],
        ]);
        const n = frame!.notifications[0];
        expect(n.collapseId).toBe('reply:t1');
        expect(n.payload).toEqual({
            aps: { alert: { title: 'Fix the build', body: 'Done — 3 files changed.' }, sound: 'default', 'thread-id': 't1' },
            alma: { kind: 'reply', threadId: 't1' },
        });
    });

    it('names the Mac it came from, so a phone paired with several can switch to it', () => {
        const { service } = harness({ pairingKey: '0123456789abcdef' });
        service.registerDevice({ token: TOKEN_A });
        const frame = service.notify({ threadId: 't1', title: 'x', body: 'y', kind: 'reply' });
        expect(frame!.notifications[0].payload.alma).toEqual({ kind: 'reply', threadId: 't1', mac: '0123456789abcdef' });
    });

    it('sends nothing without phones, without a body, or without a relay socket', () => {
        const offline = harness({ connected: false });
        offline.service.registerDevice({ token: TOKEN_A });
        expect(offline.service.notify({ threadId: 't', title: 'x', body: 'y', kind: 'reply' })).toBeNull();

        const { sent, service } = harness();
        expect(service.notify({ threadId: 't', title: 'x', body: 'y', kind: 'reply' })).toBeNull();
        service.registerDevice({ token: TOKEN_A });
        expect(service.notify({ threadId: 't', title: 'x', body: '   ', kind: 'reply' })).toBeNull();
        expect(sent).toHaveLength(0);
    });

    it('clamps long previews and collapses whitespace', () => {
        const { service } = harness();
        service.registerDevice({ token: TOKEN_A });
        const frame = service.notify({ threadId: 't', title: 'T'.repeat(200), body: 'a\n\n b '.repeat(100), kind: 'question', data: { requestId: 'q1' } });
        const alert = (frame!.notifications[0].payload.aps as { alert: { title: string; body: string } }).alert;
        expect(alert.title.length).toBeLessThanOrEqual(80);
        expect(alert.body.length).toBeLessThanOrEqual(180);
        expect(alert.body).not.toMatch(/\n/);
        expect(frame!.notifications[0].payload.alma).toEqual({ kind: 'question', threadId: 't', requestId: 'q1' });
    });
});

describe('MobilePushService.handleResult', () => {
    it('forgets tokens APNs reports as dead and keeps the rest', () => {
        const { rows, service } = harness();
        service.registerDevice({ token: TOKEN_A });
        service.registerDevice({ token: TOKEN_B });
        service.handleResult({
            t: 'pushed',
            id: 'p1',
            results: [
                { token: TOKEN_A, status: 410, reason: 'Unregistered' },
                { token: TOKEN_B, status: 429, reason: 'TooManyRequests' },
            ],
        });
        expect([...rows.keys()]).toEqual([TOKEN_B]);
        service.handleResult({ t: 'pushed', id: 'p2', results: [{ token: TOKEN_B, status: 400, reason: 'BadDeviceToken' }] });
        expect(rows.size).toBe(0);
    });

    it('ignores an unsupported relay without touching the registry', () => {
        const { rows, service } = harness();
        service.registerDevice({ token: TOKEN_A });
        service.handleResult({ t: 'pushed', id: 'p1', unsupported: true });
        expect(rows.size).toBe(1);
    });
});
