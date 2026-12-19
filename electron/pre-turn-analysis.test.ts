import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ANALYSIS_HEAD_START_MS, analysisWaitMs, capAnalysis, headStartMs, PRE_TURN_ANALYSIS_TIMEOUT_MS } from './pre-turn-analysis';

// X: @Xezn_w — "每一次请求回复开始的时候，都会调用一次工具模型。这很慢": the reply
// waited for the tool and skill picks (tool model calls) for up to 30 s, every turn.
describe('pre-turn analysis waits', () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it('waits for the tool and skill picks only a head start, the memories the full cap', () => {
        expect(analysisWaitMs('tools')).toBe(ANALYSIS_HEAD_START_MS);
        expect(analysisWaitMs('skills')).toBe(ANALYSIS_HEAD_START_MS);
        expect(ANALYSIS_HEAD_START_MS).toBeLessThanOrEqual(2_000);
        expect(analysisWaitMs('memory')).toBe(PRE_TURN_ANALYSIS_TIMEOUT_MS);
        // Unpicked skills hidden: the picks are the only way a skill reaches the turn.
        expect(analysisWaitMs('skills', { hideOtherSkills: true })).toBe(PRE_TURN_ANALYSIS_TIMEOUT_MS);
        expect(analysisWaitMs('tools', { hideOtherSkills: true })).toBe(ANALYSIS_HEAD_START_MS);
    });

    // Discord: jujuxia — 2 s was too short for a slow tool model or provider.
    it('waits for the picks as long as chat.autoSelectWaitSeconds says', () => {
        expect(headStartMs(undefined)).toBe(ANALYSIS_HEAD_START_MS);
        expect(headStartMs('10')).toBe(ANALYSIS_HEAD_START_MS);
        expect(headStartMs(0)).toBe(ANALYSIS_HEAD_START_MS);
        expect(headStartMs(Number.NaN)).toBe(ANALYSIS_HEAD_START_MS);
        expect(headStartMs(10)).toBe(10_000);
        expect(headStartMs(0.2)).toBe(1_000);
        expect(headStartMs(120)).toBe(PRE_TURN_ANALYSIS_TIMEOUT_MS);
        expect(analysisWaitMs('tools', { headStartMs: 5_000 })).toBe(5_000);
        expect(analysisWaitMs('skills', { headStartMs: 5_000 })).toBe(5_000);
        expect(analysisWaitMs('skills', { headStartMs: 5_000, hideOtherSkills: true })).toBe(PRE_TURN_ANALYSIS_TIMEOUT_MS);
        expect(analysisWaitMs('memory', { headStartMs: 5_000 })).toBe(PRE_TURN_ANALYSIS_TIMEOUT_MS);
    });

    it('does not hold the reply behind a slow tool model call', async () => {
        const toolModelCall = new Promise<string[]>(() => {}); // never answers
        let late = false;
        const progress: string[] = [];
        const picks = capAnalysis(
            async live => {
                progress.push(live() ? 'analyzing' : 'late');
                await toolModelCall;
                late = true;
                return ['x'];
            },
            analysisWaitMs('skills'),
            () => null,
            () => null
        );
        let settled: string[] | null | undefined;
        void picks.then(v => (settled = v));
        await vi.advanceTimersByTimeAsync(ANALYSIS_HEAD_START_MS - 1);
        expect(settled).toBeUndefined();
        await vi.advanceTimersByTimeAsync(1);
        expect(settled).toBeNull(); // the reply goes on without the picks
        expect(late).toBe(false);
        expect(progress).toEqual(['analyzing']);
    });

    it('uses an answer that comes in time, and stops a late one from reporting progress', async () => {
        let resolveCall!: (v: string[]) => void;
        const call = new Promise<string[]>(r => (resolveCall = r));
        expect(await capAnalysis(async () => ['fast'], 2_000, () => ['timeout'], () => ['error'])).toEqual(['fast']);
        expect(await capAnalysis(async () => Promise.reject(new Error('boom')), 2_000, () => ['timeout'], () => ['error'])).toEqual(['error']);

        let liveAfter: boolean | undefined;
        const slow = capAnalysis(
            async live => {
                const v = await call;
                liveAfter = live();
                return v;
            },
            100,
            () => ['timeout'],
            () => ['error']
        );
        await vi.advanceTimersByTimeAsync(100);
        expect(await slow).toEqual(['timeout']);
        resolveCall(['late']);
        await vi.advanceTimersByTimeAsync(0);
        expect(liveAfter).toBe(false);
    });
});
