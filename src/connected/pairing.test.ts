import { describe, expect, it } from 'vitest';
import { consumeConnectedDirect, consumeConnectedPairing } from './pairing';
describe('temporary handoff credentials', () => {
    const fragment = '#connect?' + new URLSearchParams({ u: 'https://relay.test', k: 'A'.repeat(43), e2e: '1' });
    function session() {
        const values = new Map<string, string>();
        return {
            getItem: (key: string) => values.get(key) || null,
            setItem: (key: string, value: string) => {
                values.set(key, value);
            },
            removeItem: (key: string) => {
                values.delete(key);
            },
        };
    }
    it('reloads a scrubbed route only within the same temporary session', () => {
        const storage = session();
        const initial = consumeConnectedPairing(storage, fragment);
        expect(initial).not.toBeNull();
        expect(consumeConnectedPairing(storage, '#/chat/thread')).toEqual(initial);
        expect(consumeConnectedPairing(session(), '#/chat/thread')).toBeNull();
    });
    it('never silently falls back to a previous host after an invalid new pairing', () => {
        const storage = session();
        consumeConnectedPairing(storage, fragment);
        expect(consumeConnectedPairing(storage, '#connect?bad-link')).toBeNull();
        expect(consumeConnectedPairing(storage, '#/')).toBeNull();
    });
    it('keeps the LAN-direct socket for a reload and drops anything else', () => {
        const storage = session();
        const d = 'ws://192.168.1.20:23003/__alma_e2e__';
        expect(consumeConnectedDirect(storage, `${fragment}&d=${encodeURIComponent(d)}`)).toBe(d);
        expect(consumeConnectedDirect(storage, '#/chat/thread')).toBe(d);
        expect(consumeConnectedDirect(storage, fragment)).toBeUndefined();
        expect(consumeConnectedDirect(storage, '#/')).toBeUndefined();
        expect(consumeConnectedDirect(storage, `${fragment}&d=${encodeURIComponent('wss://evil.test/x')}`)).toBeUndefined();
    });
});
