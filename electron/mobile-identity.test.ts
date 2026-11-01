import { createHash } from 'crypto';
import { describe, expect, it } from 'vitest';
import { autoDeviceName, macDisplayName, mobilePairingKey, resolveDeviceName, setCustomDeviceName } from './mobile-identity';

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

    it('resolves a custom name, falling back to the automatic one', () => {
        expect(resolveDeviceName('Studio Mac', 'auto')).toBe('Studio Mac');
        expect(resolveDeviceName('  Studio \n  Mac  ', 'auto')).toBe('Studio Mac');
        expect(resolveDeviceName('', 'auto')).toBe('auto');
        expect(resolveDeviceName('   ', 'auto')).toBe('auto');
        expect(resolveDeviceName(undefined, 'auto')).toBe('auto');
        expect(resolveDeviceName(null, 'auto')).toBe('auto');
        expect(resolveDeviceName(42, 'auto')).toBe('auto');
        expect(resolveDeviceName('x'.repeat(100), 'auto')).toHaveLength(60);
    });

    it('advertises the custom name while set and the automatic one once cleared', () => {
        const auto = autoDeviceName();
        try {
            setCustomDeviceName('Living Room iMac');
            expect(macDisplayName()).toBe('Living Room iMac');
            setCustomDeviceName('Office Mac');
            expect(macDisplayName()).toBe('Office Mac');
            setCustomDeviceName('');
            expect(macDisplayName()).toBe(auto);
            setCustomDeviceName('Office Mac');
            setCustomDeviceName(undefined);
            expect(macDisplayName()).toBe(auto);
        } finally {
            setCustomDeviceName(undefined);
        }
    });
});
