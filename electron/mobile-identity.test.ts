import { createHash } from 'crypto';
import { describe, expect, it } from 'vitest';
import { macDisplayName, mobilePairingKey } from './mobile-identity';

describe('mobile identity', () => {
    it('keys a pairing by a short hash of its connect code', () => {
        const expected = createHash('sha256').update('abc-123').digest('hex').slice(0, 16);
        expect(mobilePairingKey('abc-123')).toBe(expected);
        expect(mobilePairingKey(' abc-123 ')).toBe(expected);
        expect(mobilePairingKey('')).toBeNull();
        expect(mobilePairingKey(undefined)).toBeNull();
    });

    it('always has a name for this machine', () => {
        const name = macDisplayName();
        expect(name.length).toBeGreaterThan(0);
        expect(name).not.toMatch(/\.local$/i);
    });
});
