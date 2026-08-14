/**
 * A goal spends the user's money one turn at a time, so the rules that decide
 * whether to spend another are tested here rather than trusted.
 *
 * The two failure modes are not symmetric. Running one extra turn wastes tokens;
 * declaring a goal met when it is not tells the user work is finished when it
 * isn't. Every ambiguous case below therefore resolves to "not met".
 */

import { describe, expect, it } from 'vitest';
import {
    applyDecision,
    buildTranscript,
    createGoal,
    decideAfterTurn,
    isGoalActive,
    isGoalRunning,
    MAX_CONDITION_LENGTH,
    MAX_GOAL_TURNS,
    parseVerdict,
} from './goal';

describe('createGoal', () => {
    it('trims and keeps the condition', () => {
        expect(createGoal('  tests pass  ').condition).toBe('tests pass');
    });

    it('refuses an empty condition', () => {
        expect(() => createGoal('   ')).toThrow();
    });

    it('bounds the condition, because it is prepended to every evaluation', () => {
        expect(createGoal('x'.repeat(MAX_CONDITION_LENGTH + 500)).condition.length).toBe(MAX_CONDITION_LENGTH);
    });
});

describe('parseVerdict', () => {
    it('reads a clean answer', () => {
        expect(parseVerdict('{"met": true, "reason": "all 12 tests passed"}')).toEqual({ met: true, reason: 'all 12 tests passed' });
    });

    it('reads an answer wrapped in prose or a fence', () => {
        expect(parseVerdict('Here is my verdict:\n```json\n{"met": false, "reason": "lint still fails"}\n```').met).toBe(false);
        expect(parseVerdict('```\n{"met": true, "reason": "clean"}\n```').met).toBe(true);
    });

    it('treats an unusable answer as NOT met', () => {
        // The asymmetry that matters: guessing "met" would report finished work
        // that was never done.
        for (const raw of ['', 'yes', 'I think so', '{"met": "true"}', 'null', '{broken']) {
            expect(parseVerdict(raw).met, JSON.stringify(raw)).toBe(false);
        }
    });

    it('says why it could not read the answer', () => {
        expect(parseVerdict('maybe?').reason).toContain('no usable verdict');
    });

    it('caps the reason so it cannot bloat the next prompt', () => {
        expect(parseVerdict(`{"met": false, "reason": "${'x'.repeat(500)}"}`).reason.length).toBe(200);
    });
});

describe('decideAfterTurn', () => {
    const goal = createGoal('npm test exits 0');

    it('does nothing when no goal is active', () => {
        expect(decideAfterTurn(null, { met: false, reason: 'x' }).action).toBe('none');
        expect(decideAfterTurn({ ...goal, achievedAt: Date.now() }, { met: false, reason: 'x' }).action).toBe('none');
    });

    it('clears the goal when the condition is met', () => {
        expect(decideAfterTurn(goal, { met: true, reason: 'tests green' })).toEqual({ action: 'achieved', reason: 'tests green' });
    });

    it('continues, and carries the reason into the next turn as guidance', () => {
        const d = decideAfterTurn(goal, { met: false, reason: 'two tests still failing' });
        expect(d.action).toBe('continue');
        if (d.action !== 'continue') throw new Error('unreachable');
        expect(d.nextTurnGuidance).toContain('npm test exits 0');
        expect(d.nextTurnGuidance).toContain('two tests still failing');
    });

    it('stops at the hard ceiling instead of running forever', () => {
        // A goal can be driven by a channel message with nobody watching, and
        // every turn costs real money, so the ceiling is not advisory.
        const nearlyDone = { ...goal, turnsEvaluated: MAX_GOAL_TURNS - 1 };
        const d = decideAfterTurn(nearlyDone, { met: false, reason: 'still failing' });
        expect(d.action).toBe('exhausted');
        if (d.action !== 'exhausted') throw new Error('unreachable');
        expect(d.reason).toContain(String(MAX_GOAL_TURNS));
        expect(d.reason).toContain('still failing');
    });

    it('still honours a met condition on the very last turn', () => {
        const nearlyDone = { ...goal, turnsEvaluated: MAX_GOAL_TURNS - 1 };
        expect(decideAfterTurn(nearlyDone, { met: true, reason: 'green' }).action).toBe('achieved');
    });
});

describe('applyDecision', () => {
    it('counts the turn and accumulates spend', () => {
        const g = applyDecision(createGoal('c'), { action: 'continue', reason: 'r', nextTurnGuidance: 'g' }, 1200);
        expect(g.turnsEvaluated).toBe(1);
        expect(g.tokensSpent).toBe(1200);
        expect(isGoalActive(g)).toBe(true);
    });

    it('finishes the goal on achieved and on exhausted', () => {
        const achieved = applyDecision(createGoal('c'), { action: 'achieved', reason: 'done' });
        expect(isGoalActive(achieved)).toBe(false);
        expect(achieved.lastReason).toBe('done');

        const exhausted = applyDecision(createGoal('c'), { action: 'exhausted', reason: 'gave up' });
        expect(isGoalActive(exhausted)).toBe(false);
    });
});

describe('buildTranscript', () => {
    it('keeps the tail, where the evidence is', () => {
        const msgs = Array.from({ length: 40 }, (_, i) => ({ role: 'assistant', text: `line ${i}` }));
        const out = buildTranscript(msgs, 120);
        expect(out).toContain('line 39');
        expect(out).not.toContain('line 0');
        expect(out).toContain('[earlier turns omitted]');
    });

    it('keeps everything when it fits', () => {
        const out = buildTranscript([
            { role: 'user', text: 'hi' },
            { role: 'assistant', text: 'hello' },
        ]);
        expect(out).not.toContain('omitted');
        expect(out).toContain('user: hi');
    });
});

describe('pausing', () => {
    it('keeps the goal but stops it spending turns', () => {
        // Pause must not be a disguised clear: the condition, the turn count and
        // the last verdict all have to survive so it can resume where it was.
        const paused = { ...createGoal('tests pass'), turnsEvaluated: 3, lastReason: 'two left', pausedAt: Date.now() };
        expect(isGoalActive(paused)).toBe(true);
        expect(isGoalRunning(paused)).toBe(false);
        expect(decideAfterTurn(paused, { met: false, reason: 'still two left' }).action).toBe('none');
        expect(paused.turnsEvaluated).toBe(3);
    });

    it('runs again once resumed', () => {
        const resumed = { ...createGoal('tests pass'), turnsEvaluated: 3, pausedAt: undefined };
        expect(isGoalRunning(resumed)).toBe(true);
        expect(decideAfterTurn(resumed, { met: false, reason: 'x' }).action).toBe('continue');
    });

    it('does not resurrect a finished goal', () => {
        expect(isGoalRunning({ ...createGoal('c'), achievedAt: Date.now() })).toBe(false);
    });
});
