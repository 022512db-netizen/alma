import { describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', () => ({ app: { getPath: () => '/tmp' }, session: {} }));
vi.mock('./database-sqlite', () => ({ databaseService: { getSettings: () => null } }));

const { describeTimeoutSource, normalizeStoredNetworkTimeouts } = await import('./network');

describe('normalizeStoredNetworkTimeouts', () => {
    it('stores the request timeout that actually applies, not an out-of-range one', () => {
        expect(normalizeStoredNetworkTimeouts({ timeout: 300_000 }).timeout).toBe(120_000);
        expect(normalizeStoredNetworkTimeouts({ timeout: 1_000 }).timeout).toBe(5_000);
        expect(normalizeStoredNetworkTimeouts({ timeout: 'abc' }).timeout).toBe(30_000);
    });

    it('keeps llmTimeout 0 (no limit) and clamps it to an hour', () => {
        expect(normalizeStoredNetworkTimeouts({ llmTimeout: 0 }).llmTimeout).toBe(0);
        expect(normalizeStoredNetworkTimeouts({ llmTimeout: 600_000 }).llmTimeout).toBe(600_000);
        expect(normalizeStoredNetworkTimeouts({ llmTimeout: 9_999_999 }).llmTimeout).toBe(3_600_000);
    });

    it('leaves absent fields absent', () => {
        expect(normalizeStoredNetworkTimeouts({ retryAttempts: 2 })).toEqual({ retryAttempts: 2 });
    });
});

describe('describeTimeoutSource', () => {
    it('names the setting and its range', () => {
        expect(describeTimeoutSource({})).toContain('network.timeout');
        expect(describeTimeoutSource({})).toContain('5–120s');
        expect(describeTimeoutSource({ almaTimeoutMs: 300_000 })).toContain('network.llmTimeout');
    });
});
