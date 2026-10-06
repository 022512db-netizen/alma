import { describe, expect, it } from 'vitest';
import { RemoteHostStore, type RemoteHostSealer } from './remoteHandoffHosts';

const CODE_A = 'a'.repeat(43);
const CODE_B = 'b'.repeat(43);
const link = (code: string, relay = 'https://relay.alma.now') => `alma://connect?u=${encodeURIComponent(relay)}&k=${code}&e2e=1`;

function setup(available = true) {
    let file: string | null = null;
    const sealer: RemoteHostSealer = {
        available: () => available,
        seal: text => Buffer.from(`sealed:${text}`).toString('base64'),
        unseal: sealed =>
            Buffer.from(sealed, 'base64')
                .toString()
                .replace(/^sealed:/, ''),
    };
    let tick = 0;
    const store = new RemoteHostStore({ read: () => file, write: text => (file = text) }, sealer, () => new Date(Date.UTC(2026, 9, 7, 0, 0, tick++)));
    return { store, raw: () => file };
}

describe('RemoteHostStore', () => {
    it('remembers a host without writing the key in plain text, and opens it again', () => {
        const { store, raw } = setup();
        const saved = store.remember(link(CODE_A), ' Office Mac ');
        expect(saved.label).toBe('Office Mac');
        expect(saved.relayHost).toBe('relay.alma.now');
        expect(raw()).not.toContain(CODE_A);
        expect(store.list().map(h => h.id)).toEqual([saved.id]);
        expect(JSON.stringify(store.list())).not.toContain('sealed');
        expect(store.open(saved.id)).toBe(link(CODE_A));
    });

    it('keeps one entry per pairing code and the most recently used first', () => {
        const { store } = setup();
        const a = store.remember(link(CODE_A), 'Home');
        const b = store.remember(link(CODE_B));
        expect(b.label).toBe('relay.alma.now');
        store.remember(link(CODE_A));
        const hosts = store.list();
        expect(hosts).toHaveLength(2);
        expect(hosts[0]).toMatchObject({ id: a.id, label: 'Home' });
        store.open(b.id);
        expect(store.list()[0].id).toBe(b.id);
    });

    it('forgets a host', () => {
        const { store } = setup();
        const a = store.remember(link(CODE_A));
        store.forget(a.id);
        expect(store.list()).toEqual([]);
        expect(() => store.open(a.id)).toThrow();
    });

    it('refuses without OS encryption and rejects non-E2E links', () => {
        expect(() => setup(false).store.remember(link(CODE_A))).toThrow(/encryption/);
        expect(() => setup().store.remember(`alma://connect?u=https%3A%2F%2Frelay.alma.now&k=${CODE_A}`)).toThrow();
    });
});
