import { createCipheriv, pbkdf2Sync, randomBytes } from 'node:crypto';
import { describe, expect, it } from 'vitest';
import { SAFE_STORAGE_ELECTRON_CBC_KEY_ENV, SAFE_STORAGE_ELECTRON_KEY_ENV, SAFE_STORAGE_KEY_ENV, createSafeStorage } from './safe-storage';

const keyEnv = () => ({ [SAFE_STORAGE_KEY_ENV]: randomBytes(32).toString('base64') });

describe('headless safeStorage', () => {
    it('seals with the keychain key and takes it out of env', () => {
        const env: Record<string, string | undefined> = keyEnv();
        const ss = createSafeStorage(env, 'darwin');
        expect(env[SAFE_STORAGE_KEY_ENV]).toBeUndefined();
        expect(ss.isEncryptionAvailable()).toBe(true);
        const sealed = ss.encryptString('sk-secret-value');
        expect(sealed.includes(Buffer.from('sk-secret-value'))).toBe(false);
        expect(ss.decryptString(sealed)).toBe('sk-secret-value');
    });

    it('rejects a tampered or foreign-key ciphertext', () => {
        const a = createSafeStorage(keyEnv(), 'darwin');
        const b = createSafeStorage(keyEnv(), 'darwin');
        const sealed = a.encryptString('x');
        expect(() => b.decryptString(sealed)).toThrow();
        sealed[sealed.length - 1] ^= 1;
        expect(() => a.decryptString(sealed)).toThrow();
    });

    it('without a key: unavailable, plain bytes, as the old shim', () => {
        const ss = createSafeStorage({}, 'linux');
        expect(ss.isEncryptionAvailable()).toBe(false);
        expect(ss.encryptString('abc').toString('utf-8')).toBe('abc');
        expect(ss.decryptString(Buffer.from('abc'))).toBe('abc');
        expect(() => ss.decryptString(createSafeStorage(keyEnv(), 'linux').encryptString('abc'))).toThrow();
    });

    it('ignores a malformed key', () => {
        const ss = createSafeStorage({ [SAFE_STORAGE_KEY_ENV]: 'c2hvcnQ=' }, 'darwin');
        expect(ss.isEncryptionAvailable()).toBe(false);
    });

    it('reads what the key-less shim wrote once a key exists', () => {
        const ss = createSafeStorage(keyEnv(), 'darwin');
        expect(ss.decryptString(Buffer.from('{"token":"t"}'))).toBe('{"token":"t"}');
    });

    it("opens Electron's Windows safeStorage with Electron's key", () => {
        const ek = randomBytes(32);
        const nonce = randomBytes(12);
        const c = createCipheriv('aes-256-gcm', ek, nonce);
        const body = Buffer.concat([c.update('electron-era'), c.final(), c.getAuthTag()]);
        const blob = Buffer.concat([Buffer.from('v10'), nonce, body]);
        const ss = createSafeStorage({ ...keyEnv(), [SAFE_STORAGE_ELECTRON_KEY_ENV]: ek.toString('base64') }, 'win32');
        expect(ss.decryptString(blob)).toBe('electron-era');
        expect(() => createSafeStorage(keyEnv(), 'win32').decryptString(blob)).toThrow();
    });

    it("opens Electron's Linux v10 (peanuts) and refuses macOS v10", () => {
        const key = pbkdf2Sync('peanuts', 'saltysalt', 1, 16, 'sha1');
        const c = createCipheriv('aes-128-cbc', key, Buffer.alloc(16, ' '));
        const blob = Buffer.concat([Buffer.from('v10'), c.update('linux-era'), c.final()]);
        expect(createSafeStorage(keyEnv(), 'linux').decryptString(blob)).toBe('linux-era');
        expect(() => createSafeStorage(keyEnv(), 'darwin').decryptString(blob)).toThrow();
    });

    it("opens Electron's macOS v10 with the Keychain password's key the native app passes", () => {
        const key = pbkdf2Sync('keychain-password', 'saltysalt', 1003, 16, 'sha1');
        const c = createCipheriv('aes-128-cbc', key, Buffer.alloc(16, ' '));
        const blob = Buffer.concat([Buffer.from('v10'), c.update('mac-era'), c.final()]);
        const env: Record<string, string | undefined> = { ...keyEnv(), [SAFE_STORAGE_ELECTRON_CBC_KEY_ENV]: key.toString('base64') };
        expect(createSafeStorage(env, 'darwin').decryptString(blob)).toBe('mac-era');
        expect(env[SAFE_STORAGE_ELECTRON_CBC_KEY_ENV]).toBeUndefined();
        const wrong = pbkdf2Sync('other', 'saltysalt', 1003, 16, 'sha1').toString('base64');
        expect(() => createSafeStorage({ ...keyEnv(), [SAFE_STORAGE_ELECTRON_CBC_KEY_ENV]: wrong }, 'darwin').decryptString(blob)).toThrow();
        // A 32-byte value is not a CBC key.
        expect(() => createSafeStorage({ ...keyEnv(), [SAFE_STORAGE_ELECTRON_CBC_KEY_ENV]: randomBytes(32).toString('base64') }, 'darwin').decryptString(blob)).toThrow();
    });
});
