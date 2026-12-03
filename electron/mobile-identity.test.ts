import { createHash } from 'crypto';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { autoDeviceName, DEVICE_ID_FILE, macDisplayName, mobilePairingKey, resolveDeviceName, setCustomDeviceName, stableDeviceId } from './mobile-identity';

describe('mobile identity', () => {
    it('makes a device id once and keeps it (Discord: Been)', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-devid-'));
        const id = stableDeviceId(dir);
        expect(id).toMatch(/^[0-9a-f-]{36}$/);
        expect(fs.readFileSync(path.join(dir, DEVICE_ID_FILE), 'utf8')).toBe(id);
        expect(stableDeviceId(dir)).toBe(id);
        // One the Go server wrote first is the one served.
        const other = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-devid-'));
        fs.writeFileSync(path.join(other, DEVICE_ID_FILE), '0123456789abcdef0123\n');
        expect(stableDeviceId(other)).toBe('0123456789abcdef0123');
        // Nowhere to keep it: no id rather than a new one each time.
        expect(stableDeviceId(path.join(dir, 'missing', 'deeper'))).toBeNull();
    });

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
