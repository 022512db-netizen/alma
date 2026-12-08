import { describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', () => ({ app: { getVersion: () => '0.0.0', getPath: () => '/tmp' }, session: {} }));
vi.mock('./database-sqlite', () => ({ databaseService: { getSettings: () => ({}) } }));

import { MAX_RETRY_AFTER_MS, retryAfterMs, retryDelayMs } from './network';

// GitHub alma-releases#919 (Discord: ziop): a 429 backs off long enough to
// reach past a rate-limit window, and a Retry-After is waited out.
describe('retryDelayMs', () => {
    const now = Date.UTC(2026, 11, 8, 10, 0, 0);
    const h = (init: Record<string, string>) => new Headers(init);

    it('backs off 250ms–5s for errors and 5xx, 1s–30s for 429', () => {
        expect(retryDelayMs(0, null)).toBe(250);
        expect(retryDelayMs(9, 503)).toBe(5_000);
        expect(retryDelayMs(0, 429)).toBe(1_000);
        expect(retryDelayMs(9, 429)).toBe(30_000);
    });

    it('waits out a longer Retry-After in seconds, ms or an HTTP date', () => {
        expect(retryDelayMs(0, 429, h({ 'retry-after': '20' }), now)).toBe(20_000);
        expect(retryDelayMs(0, 503, h({ 'retry-after-ms': '1500' }), now)).toBe(1_500);
        expect(retryDelayMs(0, 429, h({ 'retry-after': new Date(now + 45_000).toUTCString() }), now)).toBe(45_000);
        expect(retryDelayMs(3, 429, h({ 'retry-after': '1' }), now)).toBe(8_000);
        expect(retryAfterMs(h({ 'retry-after': 'soon' }), now)).toBeNull();
    });

    it('gives up on a Retry-After longer than a window', () => {
        expect(retryDelayMs(0, 429, h({ 'retry-after': String(MAX_RETRY_AFTER_MS / 1000 + 1) }), now)).toBeNull();
    });
});
