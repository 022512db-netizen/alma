import { randomBytes } from 'node:crypto';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createSafeStorage, type SafeStorageLike } from '../headless/safe-storage';

type Row = { name: string; encryptedValue: string; note: string | null; env: number; createdAt: string; updatedAt: string };
const h = vi.hoisted(() => ({ rows: new Map<string, Row>(), ss: null as SafeStorageLike | null }));

// The shim's keychainSafeStorage, made by load() for each "launch".
vi.mock('../headless/electron-shim', () => ({
    safeStorage: { isEncryptionAvailable: () => false, encryptString: () => Buffer.alloc(0), decryptString: () => '' },
    keychainSafeStorage: {
        isEncryptionAvailable: () => h.ss!.isEncryptionAvailable(),
        encryptString: (s: string) => h.ss!.encryptString(s),
        decryptString: (b: Buffer) => h.ss!.decryptString(b),
    },
}));

vi.mock('../database-sqlite', () => ({
    databaseService: {
        listSecrets: () => [...h.rows.values()],
        getSecret: (name: string) => h.rows.get(name),
        deleteSecret: (name: string) => h.rows.delete(name),
        upsertSecret: (e: { name: string; encryptedValue: string; note: string | null; env: number }) => {
            const now = new Date().toISOString();
            const row = { createdAt: h.rows.get(e.name)?.createdAt ?? now, ...e, updatedAt: now };
            h.rows.set(e.name, row);
            return row;
        },
    },
}));

const plainRow = (name: string, value: string): Row => ({
    name,
    encryptedValue: 'plain:' + Buffer.from(value).toString('base64'),
    note: 'n',
    env: 1,
    createdAt: 'c',
    updatedAt: 'u',
});

async function load(key: string) {
    vi.resetModules();
    h.ss = createSafeStorage(key ? { ALMA_SAFE_STORAGE_KEY: key } : {});
    return (await import('./secretsService')).secretsService;
}

describe('secretsService with the native keychain key', () => {
    beforeEach(() => h.rows.clear());

    it('seals stored plain values at startup and keeps them readable', async () => {
        h.rows.set('GH_TOKEN', plainRow('GH_TOKEN', 'ghp_1234567890'));
        const svc = await load(randomBytes(32).toString('base64'));
        svc.encryptStoredSecrets();
        const row = h.rows.get('GH_TOKEN')!;
        expect(row.encryptedValue.startsWith('enc:')).toBe(true);
        expect(row.note).toBe('n');
        expect(row.env).toBe(1);
        expect(svc.getEnvSecrets()).toEqual({ GH_TOKEN: 'ghp_1234567890' });
        expect(svc.list()[0].encrypted).toBe(true);
    });

    it('writes new values sealed', async () => {
        const svc = await load(randomBytes(32).toString('base64'));
        svc.set('API_KEY', 'sk-abcdef');
        expect(h.rows.get('API_KEY')!.encryptedValue.startsWith('enc:')).toBe(true);
        expect(h.rows.get('API_KEY')!.encryptedValue).not.toContain(Buffer.from('sk-abcdef').toString('base64'));
        expect(svc.getEnvSecrets()).toEqual({ API_KEY: 'sk-abcdef' });
    });

    it("leaves a value it can't open alone", async () => {
        const foreign = 'enc:' + Buffer.from('v10' + 'x'.repeat(29)).toString('base64');
        h.rows.set('OLD', { ...plainRow('OLD', ''), encryptedValue: foreign });
        const svc = await load(randomBytes(32).toString('base64'));
        svc.encryptStoredSecrets();
        expect(h.rows.get('OLD')!.encryptedValue).toBe(foreign);
        expect(svc.getEnvSecrets()).toEqual({});
    });
});

describe('secretsService without a keychain', () => {
    beforeEach(() => h.rows.clear());

    it('keeps plain values plain and readable, and stores new ones plain', async () => {
        h.rows.set('GH_TOKEN', plainRow('GH_TOKEN', 'ghp_1234567890'));
        const svc = await load('');
        svc.encryptStoredSecrets();
        expect(h.rows.get('GH_TOKEN')!.encryptedValue.startsWith('plain:')).toBe(true);
        svc.set('API_KEY', 'sk-abcdef');
        expect(h.rows.get('API_KEY')!.encryptedValue.startsWith('plain:')).toBe(true);
        expect(svc.getEnvSecrets()).toEqual({ GH_TOKEN: 'ghp_1234567890', API_KEY: 'sk-abcdef' });
        expect(svc.list().every(s => !s.encrypted)).toBe(true);
    });

    it('a key that went missing keeps sealed values in place', async () => {
        const key = randomBytes(32).toString('base64');
        let svc = await load(key);
        svc.set('API_KEY', 'sk-abcdef');
        const sealed = h.rows.get('API_KEY')!.encryptedValue;
        svc = await load('');
        svc.encryptStoredSecrets();
        expect(svc.getEnvSecrets()).toEqual({});
        expect(h.rows.get('API_KEY')!.encryptedValue).toBe(sealed);
        svc = await load(key);
        expect(svc.getEnvSecrets()).toEqual({ API_KEY: 'sk-abcdef' });
    });
});
