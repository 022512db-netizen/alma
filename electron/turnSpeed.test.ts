import { describe, expect, it } from 'vitest';
import { turnTokensPerSecond } from './turnSpeed';

describe('turnTokensPerSecond (Discord: G)', () => {
    it('counts every step over model time, not the last step over the whole turn', () => {
        // 3 steps of a thinking model with tool runs between them; totalUsage
        // would be the last step's 809 tokens over ~183 s of turn = 4.42.
        const steps = [
            { usage: { outputTokens: 1200 }, performance: { responseTimeMs: 40_000 } },
            { usage: { outputTokens: 900 }, performance: { responseTimeMs: 30_000 } },
            { usage: { outputTokens: 809 }, performance: { responseTimeMs: 27_000 } },
        ];
        expect(turnTokensPerSecond(steps, { outputTokens: 809, streamingDurationMs: 183_000 })).toBe(29.99);
    });

    it('falls back to output over the streaming window when steps have no timings', () => {
        expect(turnTokensPerSecond([{ usage: { outputTokens: 100 } }], { outputTokens: 100, streamingDurationMs: 4000 })).toBe(25);
        expect(turnTokensPerSecond(undefined, { outputTokens: 100, streamingDurationMs: 0 })).toBeUndefined();
    });

    it('skips steps without timings and ignores zero-token turns', () => {
        const steps = [
            { usage: { outputTokens: 50 }, performance: { responseTimeMs: 1000 } },
            { usage: { outputTokens: 999 } },
        ];
        expect(turnTokensPerSecond(steps, {})).toBe(50);
        expect(turnTokensPerSecond([{ usage: { outputTokens: 0 }, performance: { responseTimeMs: 1000 } }], {})).toBeUndefined();
    });
});
