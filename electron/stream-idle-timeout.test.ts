import { describe, expect, it } from 'vitest';
import { autoStreamIdleTimeoutMs } from './stream-idle-timeout';

describe('autoStreamIdleTimeoutMs', () => {
    const base = 60_000;
    const turn = { cron: false, imageGen: false, reasoning: false, acp: false };
    it('keeps the tiers', () => {
        expect(autoStreamIdleTimeoutMs(base, turn)).toBe(60_000);
        expect(autoStreamIdleTimeoutMs(base, { ...turn, reasoning: true })).toBe(240_000);
        expect(autoStreamIdleTimeoutMs(base, { ...turn, imageGen: true })).toBe(180_000);
        expect(autoStreamIdleTimeoutMs(base, { ...turn, cron: true, acp: true })).toBe(300_000);
    });
    it('gives an ACP agent the thinking tier, whatever its model id (Discord: oneideals)', () => {
        expect(autoStreamIdleTimeoutMs(base, { ...turn, acp: true })).toBe(240_000);
    });
});
