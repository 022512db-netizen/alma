import { describe, expect, it } from 'vitest';
import { parseRemoteHandoffPairing, remoteHandoffHash } from './remoteHandoff';
const code = 'A'.repeat(43);
const link = (origin: string, key = code, e2e = '1') => `alma://connect?${new URLSearchParams({ u: origin, k: key, e2e })}`;
describe('private project handoff pairing', () => {
    it('accepts encrypted HTTPS pairing and keeps keys in the fragment', () => {
        const pairing = parseRemoteHandoffPairing(link('https://relay.alma.now'))!;
        const url = new URL('https://client.invalid/connected.html');
        url.hash = remoteHandoffHash(pairing);
        expect(url.search).toBe('');
        expect(url.hash).toContain(code);
        expect(pairing.relayOrigin).toBe('https://relay.alma.now');
    });
    it.each([
        'http://public.example',
        'http://localhost.evil',
        'javascript:alert(1)',
        'https://user:password@example.com',
        'https://example.com/?secret=x',
        'https://example.com/#x',
    ])('rejects unsafe relay %s', origin => {
        expect(parseRemoteHandoffPairing(link(origin))).toBeNull();
    });
    it('rejects plaintext and malformed keys, but supports loopback-only local tests', () => {
        expect(parseRemoteHandoffPairing(link('https://relay.alma.now', code, '0'))).toBeNull();
        expect(parseRemoteHandoffPairing(link('https://relay.alma.now', 'short'))).toBeNull();
        expect(parseRemoteHandoffPairing(link('http://127.0.0.1:18795'))).not.toBeNull();
    });
});
