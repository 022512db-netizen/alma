import { createCipheriv, pbkdf2Sync, randomBytes } from 'node:crypto';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { SAFE_STORAGE_ELECTRON_CBC_KEY_ENV, SAFE_STORAGE_KEY_ENV, createSafeStorage } from '../headless/safe-storage';
import { createPluginSecretStorage } from './context';

const dirs: string[] = [];
const tmp = () => {
    const d = fs.mkdtempSync(path.join(os.tmpdir(), 'plugin-secrets-'));
    dirs.push(d);
    return d;
};
afterEach(() => {
    for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
});

const nativeKey = randomBytes(32).toString('base64');
const macPassword = 'keychain-password';
const macKey = pbkdf2Sync(macPassword, 'saltysalt', 1003, 16, 'sha1');

// What Electron Alma wrote on macOS: safeStorage "v10" (AES-128-CBC) in the
// alma-safestorage-v1 envelope.
function electronMacFile(dir: string, secrets: Record<string, string>) {
    const c = createCipheriv('aes-128-cbc', macKey, Buffer.alloc(16, ' '));
    const sealed = Buffer.concat([Buffer.from('v10'), c.update(JSON.stringify(secrets)), c.final()]);
    fs.writeFileSync(path.join(dir, 'secrets.json'), JSON.stringify({ format: 'alma-safestorage-v1', data: sealed.toString('base64') }, null, 2));
}

const read = (dir: string, name = 'secrets.json') => JSON.parse(fs.readFileSync(path.join(dir, name), 'utf-8'));

describe('plugin secret storage', () => {
    it("opens Electron Alma's macOS secrets with the passed key and reseals them with the native key", async () => {
        const dir = tmp();
        electronMacFile(dir, { token: 'electron-era' });
        const ss = createSafeStorage({ [SAFE_STORAGE_KEY_ENV]: nativeKey, [SAFE_STORAGE_ELECTRON_CBC_KEY_ENV]: macKey.toString('base64') }, 'darwin');
        const store = createPluginSecretStorage(dir, 'auth', ss);
        expect(await store.get('token')).toBe('electron-era');
        const f = read(dir);
        expect(f.format).toBe('alma-safestorage-v1');
        expect(Buffer.from(f.data, 'base64').subarray(0, 4)).toEqual(Buffer.from([0, 0x61, 0x6e, 0x31]));
        // The next launch needs only the native key.
        const next = createPluginSecretStorage(dir, 'auth', createSafeStorage({ [SAFE_STORAGE_KEY_ENV]: nativeKey }, 'darwin'));
        expect(await next.get('token')).toBe('electron-era');
    });

    it('keeps an unreadable file aside before writing over it', async () => {
        const dir = tmp();
        electronMacFile(dir, { token: 'electron-era' });
        const before = fs.readFileSync(path.join(dir, 'secrets.json'), 'utf-8');
        const ss = createSafeStorage({ [SAFE_STORAGE_KEY_ENV]: nativeKey }, 'darwin');
        const store = createPluginSecretStorage(dir, 'auth', ss);
        expect(await store.get('token')).toBeUndefined();
        // Nothing is written until the plugin stores something.
        expect(fs.readFileSync(path.join(dir, 'secrets.json'), 'utf-8')).toBe(before);
        await store.set('token', 'new');
        expect(fs.readFileSync(path.join(dir, 'secrets.json.unreadable'), 'utf-8')).toBe(before);
        expect(await createPluginSecretStorage(dir, 'auth', ss).get('token')).toBe('new');
        // A second unreadable file never replaces the first one kept.
        fs.writeFileSync(path.join(dir, 'secrets.json'), '{"format":"alma-safestorage-v1","data":"djEwAAAA"}');
        const again = createPluginSecretStorage(dir, 'auth', ss);
        await again.set('token', 'newer');
        expect(fs.readFileSync(path.join(dir, 'secrets.json.unreadable'), 'utf-8')).toBe(before);
    });

    it('adopts plaintext and key-less secrets, and stays plaintext with no key', async () => {
        const dir = tmp();
        fs.writeFileSync(path.join(dir, 'secrets.json'), JSON.stringify({ token: 'plain' }));
        const keyless = createSafeStorage({}, 'linux');
        expect(await createPluginSecretStorage(dir, 'auth', keyless).get('token')).toBe('plain');
        expect(read(dir)).toEqual({ token: 'plain' });

        // The key-less shim's envelope (UTF-8 bytes) is resealed once a key exists.
        fs.writeFileSync(path.join(dir, 'secrets.json'), JSON.stringify({ format: 'alma-safestorage-v1', data: Buffer.from('{"token":"shim"}').toString('base64') }));
        const keyed = createSafeStorage({ [SAFE_STORAGE_KEY_ENV]: nativeKey }, 'darwin');
        expect(await createPluginSecretStorage(dir, 'auth', keyed).get('token')).toBe('shim');
        expect(Buffer.from(read(dir).data, 'base64').subarray(0, 4)).toEqual(Buffer.from([0, 0x61, 0x6e, 0x31]));
        expect(fs.existsSync(path.join(dir, 'secrets.json.unreadable'))).toBe(false);
    });
});
