import { describe, expect, it } from 'vitest';
import { StepPeakSpeedTracker, decodeWindowMs, toolBusyMs, turnPeakTokensPerSecond, turnTokensPerSecond } from './turnSpeed';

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

describe('StepPeakSpeedTracker & turnPeakTokensPerSecond', () => {
    it('tracks 1s sliding window peak calibrated by exact outputTokens across steps', () => {
        let now = 0;
        const tracker = new StepPeakSpeedTracker(() => now);
        // Step 1: 1s slow (20), 1s burst (200), 1s slow (20) -> calibrated peak = 200
        for (let i = 0; i < 10; i++) {
            now = i * 100;
            tracker.observeChunk({ type: 'text-delta', text: '字'.repeat(2) });
        }
        for (let i = 0; i < 10; i++) {
            now = 1000 + i * 100;
            tracker.observeChunk({ type: 'reasoning-delta', delta: '字'.repeat(20) });
        }
        for (let i = 0; i < 10; i++) {
            now = 2000 + i * 100;
            tracker.observeChunk({ type: 'text-delta', text: '字'.repeat(2) });
        }
        expect(tracker.finishStep({ usage: { outputTokens: 240 }, performance: { responseTimeMs: 3000 } })).toBe(200);

        // Step 2: short <1s burst -> ignored, does not overwrite step 1 peak
        now = 5000;
        tracker.observeChunk({ type: 'text-delta', text: 'short reply' });
        now = 5400;
        tracker.observeChunk({ type: 'text-delta', text: ' done' });
        expect(tracker.finishStep({ usage: { outputTokens: 50 }, performance: { responseTimeMs: 400 } })).toBeUndefined();
        expect(tracker.peak).toBe(200);
    });

    it('reads peak from Go steps, falls back to tracker peak, and clamps >= avg', () => {
        const steps = [
            { performance: { peakOutputTokensPerSecond: 120.5 } },
            { performance: { peakOutputTokensPerSecond: 185.27 } },
        ];
        expect(turnPeakTokensPerSecond(steps, undefined, 90)).toBe(185.27);
        expect(turnPeakTokensPerSecond([], 140.4, 150.2)).toBe(150.2);
        expect(turnPeakTokensPerSecond([], undefined, 150.2)).toBeUndefined();
    });
});

describe('decode window (Discord: xinmm)', () => {
    it("times a step from its first output, not from the request", () => {
        const steps = [
            { usage: { outputTokens: 300 }, performance: { responseTimeMs: 5000, timeToFirstOutputMs: 2000 } },
            { usage: { outputTokens: 40 }, performance: { responseTimeMs: 900, timeToFirstOutputMs: 880 } },
        ];
        // 340 tokens over 3000 + 900 (the burst keeps its whole time).
        expect(turnTokensPerSecond(steps, {})).toBe(87.18);
        expect(decodeWindowMs(1200, undefined)).toBe(1200);
    });

    it('takes tool runs out of the fallback window, parallel runs once', () => {
        const runs = [
            { start: 1000, durationMs: 2000 },
            { start: 1500, durationMs: 2000 },
            { start: 9000, durationMs: 5000 },
            { start: 50, durationMs: 100 },
        ];
        expect(toolBusyMs(runs, 500, 10_000)).toBe(3500);
        // 569 tokens over 373.5 s, 360 s of it tools: 42.17 tok/s, not 1.52.
        expect(turnTokensPerSecond(undefined, { outputTokens: 569, streamingDurationMs: 373_493, toolBusyMs: 360_000 })).toBe(42.17);
    });
});
