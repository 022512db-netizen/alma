/**
 * OS-backed encryption for the headless server (the native desktop app's
 * backend and `alma-server`), with Electron safeStorage's interface. The
 * secrets table uses it (electron-shim keychainSafeStorage).
 *
 * The native app keeps a random 32-byte key in the OS credential store
 * (macOS Keychain, Windows Credential Manager, Linux Secret Service) and
 * hands it to the server it starts in ALMA_SAFE_STORAGE_KEY. With it,
 * encryptString seals with AES-256-GCM:
 *
 *     "\0an1" | 12-byte nonce | ciphertext | 16-byte tag
 *
 * Without it (a plain `alma-server`, or Linux with no Secret Service) it is
 * what it always was: isEncryptionAvailable() is false and the "encryption"
 * is the UTF-8 bytes, so callers keep their plaintext fallbacks.
 *
 * decryptString reads everything earlier versions wrote:
 *   - the native format above, with the key;
 *   - Electron's own safeStorage ("v10"/"v11"): on Windows with Electron's
 *     key, which the native app unseals with DPAPI and passes in
 *     ALMA_SAFE_STORAGE_ELECTRON_KEY; on Linux "v10" (Chromium's fixed
 *     "peanuts" password). macOS's needs Electron Alma's Keychain item,
 *     which another app can only read after asking the user, so it throws;
 *   - anything else is bytes the key-less shim wrote (UTF-8), returned as is.
 *
 * The keys are taken out of process.env as soon as they are read, so the
 * shells and tools the server spawns never inherit them.
 */
import { createCipheriv, createDecipheriv, pbkdf2Sync, randomBytes } from 'node:crypto';

export const SAFE_STORAGE_KEY_ENV = 'ALMA_SAFE_STORAGE_KEY';
export const SAFE_STORAGE_ELECTRON_KEY_ENV = 'ALMA_SAFE_STORAGE_ELECTRON_KEY';

const MAGIC = Buffer.from([0x00, 0x61, 0x6e, 0x31]); // "\0an1"
const NONCE = 12;
const TAG = 16;

export interface SafeStorageLike {
    isEncryptionAvailable(): boolean;
    encryptString(plainText: string): Buffer;
    decryptString(encrypted: Buffer): string;
}

/** Reads a base64 32-byte key from env and removes it from env. */
export function takeKey(env: Record<string, string | undefined>, name: string): Buffer | null {
    const v = env[name];
    delete env[name];
    if (!v) return null;
    const key = Buffer.from(v, 'base64');
    if (key.length !== 32) {
        console.warn(`[safeStorage] ${name} is not a 32-byte key; ignoring it`);
        return null;
    }
    return key;
}

function openGcm(key: Buffer, nonce: Buffer, body: Buffer): string {
    if (body.length < TAG) throw new Error('safeStorage: ciphertext too short');
    const d = createDecipheriv('aes-256-gcm', key, nonce);
    d.setAuthTag(body.subarray(body.length - TAG));
    return Buffer.concat([d.update(body.subarray(0, body.length - TAG)), d.final()]).toString('utf-8');
}

function openElectron(enc: Buffer, platform: NodeJS.Platform, electronKey: Buffer | null): string {
    if (platform === 'win32' && electronKey) {
        // "v10" | 12-byte nonce | AES-256-GCM ciphertext | tag
        return openGcm(electronKey, enc.subarray(3, 3 + NONCE), enc.subarray(3 + NONCE));
    }
    if (platform === 'linux' && enc.subarray(0, 3).toString('latin1') === 'v10') {
        const key = pbkdf2Sync('peanuts', 'saltysalt', 1, 16, 'sha1');
        const d = createDecipheriv('aes-128-cbc', key, Buffer.alloc(16, ' '));
        return Buffer.concat([d.update(enc.subarray(3)), d.final()]).toString('utf-8');
    }
    throw new Error("safeStorage: sealed by Electron Alma's safeStorage, whose key is not available here");
}

export function createSafeStorage(
    env: Record<string, string | undefined>,
    platform: NodeJS.Platform = process.platform
): SafeStorageLike {
    const key = takeKey(env, SAFE_STORAGE_KEY_ENV);
    const electronKey = takeKey(env, SAFE_STORAGE_ELECTRON_KEY_ENV);
    return {
        isEncryptionAvailable(): boolean {
            return key !== null;
        },
        encryptString(plainText: string): Buffer {
            if (!key) return Buffer.from(plainText, 'utf-8');
            const nonce = randomBytes(NONCE);
            const c = createCipheriv('aes-256-gcm', key, nonce);
            const body = Buffer.concat([c.update(plainText, 'utf-8'), c.final()]);
            return Buffer.concat([MAGIC, nonce, body, c.getAuthTag()]);
        },
        decryptString(encrypted: Buffer): string {
            const enc = Buffer.from(encrypted);
            if (enc.subarray(0, MAGIC.length).equals(MAGIC)) {
                if (!key) throw new Error('safeStorage: the OS keychain key is not available');
                return openGcm(key, enc.subarray(MAGIC.length, MAGIC.length + NONCE), enc.subarray(MAGIC.length + NONCE));
            }
            const prefix = enc.subarray(0, 3).toString('latin1');
            if (prefix === 'v10' || prefix === 'v11') return openElectron(enc, platform, electronKey);
            return enc.toString('utf-8');
        },
    };
}
