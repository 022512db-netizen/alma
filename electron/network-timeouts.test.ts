import { describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', () => ({ app: { getPath: () => '/tmp' }, session: {} }));
vi.mock('./database-sqlite', () => ({ databaseService: { getSettings: () => null } }));

const { describeTimeoutSource, normalizeStoredNetworkTimeouts, withLLMRequestDefaults, ALMA_TIMEOUT_HEADER, ALMA_RETRY_ATTEMPTS_HEADER } = await import('./network');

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

    it('keeps toolModelTimeout 0 (automatic) and clamps the rest', () => {
        expect(normalizeStoredNetworkTimeouts({ toolModelTimeout: 0 }).toolModelTimeout).toBe(0);
        expect(normalizeStoredNetworkTimeouts({ toolModelTimeout: 'x' }).toolModelTimeout).toBe(0);
        expect(normalizeStoredNetworkTimeouts({ toolModelTimeout: 1_000 }).toolModelTimeout).toBe(10_000);
        expect(normalizeStoredNetworkTimeouts({ toolModelTimeout: 90_000 }).toolModelTimeout).toBe(90_000);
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

describe('withLLMRequestDefaults', () => {
    function capture() {
        const seen: any[] = [];
        const inner = vi.fn(async (_input: any, init?: any) => {
            seen.push(init);
            return new Response('ok');
        }) as unknown as typeof fetch;
        return { seen, fetch: withLLMRequestDefaults(inner) };
    }

    // X: @AnderLu29 — a background model call (the activity analyzer) ran
    // under the 30s request timer with 3 retries: a 499 every ~30s.
    it('gives a model call that names nothing the LLM timeout and no transport retries', async () => {
        const { seen, fetch } = capture();
        await fetch('https://api.example.com/v1/chat/completions', { method: 'POST', body: '{}' });
        expect(seen[0].almaTimeoutMs).toBe(300_000);
        expect(seen[0].almaRetryAttempts).toBe(0);
        expect(describeTimeoutSource(seen[0])).toContain('network.llmTimeout');
    });

    it("leaves a caller's own hint headers or fields alone", async () => {
        const { seen, fetch } = capture();
        await fetch('https://x', { headers: { [ALMA_TIMEOUT_HEADER]: '600000', [ALMA_RETRY_ATTEMPTS_HEADER]: '2' } });
        expect(seen[0].almaTimeoutMs).toBeUndefined();
        expect(seen[0].almaRetryAttempts).toBeUndefined();
        await fetch('https://x', { almaTimeoutMs: 5_000, almaRetryAttempts: 1 } as any);
        expect(seen[1].almaTimeoutMs).toBe(5_000);
        expect(seen[1].almaRetryAttempts).toBe(1);
    });
});
