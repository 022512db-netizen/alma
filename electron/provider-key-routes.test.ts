import { describe, expect, it } from 'vitest';
import { keyRouteFor, openKey, providerForModel, publicProvider, sealKey, sealKeyRoutes } from './provider-key-routes';
import type { SafeStorageLike } from './headless/safe-storage';

// A stand-in keychain: "encrypts" by reversing the bytes.
const ss: SafeStorageLike = {
    isEncryptionAvailable: () => true,
    encryptString: (s: string) => Buffer.from(s, 'utf8').reverse(),
    decryptString: (b: Buffer) => Buffer.from(b).reverse().toString('utf8'),
};
const noKeychain: SafeStorageLike = {
    isEncryptionAvailable: () => false,
    encryptString: (s: string) => Buffer.from(s, 'utf8'),
    decryptString: (b: Buffer) => b.toString('utf8'),
};

describe('provider key routes (alma-releases#894)', () => {
    it('seals keys and opens them again', () => {
        const sealed = sealKey('sk-a', ss);
        expect(sealed.startsWith('enc:')).toBe(true);
        expect(sealed).not.toContain('sk-a');
        expect(openKey(sealed, ss)).toBe('sk-a');
        const plain = sealKey('sk-b', noKeychain);
        expect(plain.startsWith('plain:')).toBe(true);
        expect(openKey(plain, noKeychain)).toBe('sk-b');
    });

    it('routes an exact model first, then a pattern, else the provider key', () => {
        const routes = sealKeyRoutes(
            [
                { id: 'claude', apiKey: 'sk-claude', models: [], modelPatterns: ['claude-*'] },
                { id: 'sonnet', apiKey: 'sk-sonnet', models: ['claude-sonnet-4-5'] },
                { id: 'gpt', apiKey: 'sk-gpt', models: ['gpt-4o', 'gpt-4o-mini'] },
            ],
            null,
            ss
        );
        const p = { id: 'gw', apiKey: 'sk-default', keyRoutes: routes };
        expect(providerForModel(p, 'gpt-4o-mini', ss).apiKey).toBe('sk-gpt');
        expect(providerForModel(p, 'claude-sonnet-4-5', ss).apiKey).toBe('sk-sonnet');
        expect(providerForModel(p, 'Claude-Opus-4', ss).apiKey).toBe('sk-claude');
        expect(providerForModel(p, 'gemini-2.5-pro', ss).apiKey).toBe('sk-default');
        expect(keyRouteFor(routes, 'claude')).toBeUndefined();
        // A provider with no routes is left as it is.
        const plainProvider = { id: 'x', apiKey: 'k' };
        expect(providerForModel(plainProvider, 'gpt-4o', ss)).toBe(plainProvider);
    });

    it('never shows a key, and a route sent back blank keeps its stored key', () => {
        const stored = sealKeyRoutes([{ id: 'r1', name: 'GPT', apiKey: 'sk-gpt', models: ['gpt-4o'] }], null, ss);
        const shown = publicProvider({ id: 'gw', apiKey: 'sk-default', keyRoutes: stored }) as unknown as { keyRoutes: Array<Record<string, unknown>> };
        expect(JSON.stringify(shown.keyRoutes)).not.toContain('sk-gpt');
        expect(JSON.stringify(shown.keyRoutes)).not.toContain('enc:');
        expect(shown.keyRoutes[0]).toEqual({ id: 'r1', apiKey: '', models: ['gpt-4o'], name: 'GPT', hasKey: true });

        // The client edits the models and posts the masked route back.
        const next = sealKeyRoutes([{ ...shown.keyRoutes[0], models: ['gpt-4o', 'gpt-4.1'] }], stored, ss);
        expect(providerForModel({ apiKey: 'd', keyRoutes: next }, 'gpt-4.1', ss).apiKey).toBe('sk-gpt');
        // A new route without a key is dropped; no routes left is null.
        expect(sealKeyRoutes([{ id: 'new', apiKey: '', models: ['x'] }], stored, ss)).toBeNull();
        expect(sealKeyRoutes([], stored, ss)).toBeNull();
        expect(sealKeyRoutes(null, stored, ss)).toBeNull();
    });

    it('drops malformed routes', () => {
        const routes = sealKeyRoutes(
            [null, 'x', { id: '', apiKey: 'k', models: ['a'] }, { id: 'ok', apiKey: 'k', models: ['a', 'a', ' ', 3] }, { id: 'ok', apiKey: 'k2', models: ['b'] }],
            null,
            ss
        );
        expect(routes).toHaveLength(1);
        expect(routes![0].models).toEqual(['a']);
    });
});
