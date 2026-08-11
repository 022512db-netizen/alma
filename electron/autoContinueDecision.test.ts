/**
 * When is a turn unfinished?
 *
 * Reported repeatedly since 0.0.94x: generation runs halfway and stops,
 * reproducible on 方舟 and on Zhipu — different providers, same symptom, which
 * points at our side rather than theirs. Auto-continue only recognised
 * finishReason 'tool-calls' and 'length'. Both of those providers are
 * OpenAI-compatible, and the SDK maps a finish_reason it does not know to
 * 'unknown'/'other', so a turn that stopped with the model still calling tools
 * read as a turn that was simply done.
 *
 * The rule under test therefore asks what the model was DOING, not what the
 * provider called it. It is duplicated from server.ts rather than imported —
 * importing that file starts the API server — so this pins the decision.
 */

import { describe, expect, it } from 'vitest';

type Step = { finishReason: string; toolCalls: number; toolResults: number };

const shouldAutoContinue = (s: Step): boolean => {
    const stoppedMidTools = s.finishReason === 'tool-calls';
    const truncated = s.finishReason === 'length';
    const unfinishedTools = s.toolCalls > s.toolResults;
    const unrecognisedStop = s.finishReason !== 'stop' && s.finishReason !== 'error' && !stoppedMidTools && !truncated;
    return stoppedMidTools || truncated || unfinishedTools || (unrecognisedStop && s.toolCalls > 0);
};

describe('auto-continue decision', () => {
    it('continues the two cases it always did', () => {
        expect(shouldAutoContinue({ finishReason: 'tool-calls', toolCalls: 3, toolResults: 3 })).toBe(true);
        expect(shouldAutoContinue({ finishReason: 'length', toolCalls: 0, toolResults: 0 })).toBe(true);
    });

    it('continues when a provider reports an unfamiliar reason mid-tools', () => {
        // The reported case: the model was calling tools and the turn ended.
        for (const reason of ['unknown', 'other', 'sensitive', 'network_error']) {
            expect(shouldAutoContinue({ finishReason: reason, toolCalls: 2, toolResults: 2 }), reason).toBe(true);
        }
    });

    it('continues when tool calls never came back, whatever the reason says', () => {
        expect(shouldAutoContinue({ finishReason: 'stop', toolCalls: 2, toolResults: 1 })).toBe(true);
        expect(shouldAutoContinue({ finishReason: 'unknown', toolCalls: 1, toolResults: 0 })).toBe(true);
    });

    it('leaves a finished turn alone', () => {
        // The important negative: a clean stop with everything resolved must not
        // be nudged, or every completed answer grows a second one.
        expect(shouldAutoContinue({ finishReason: 'stop', toolCalls: 0, toolResults: 0 })).toBe(false);
        expect(shouldAutoContinue({ finishReason: 'stop', toolCalls: 4, toolResults: 4 })).toBe(false);
    });

    it('does not fight an error', () => {
        // Errors have their own path; continuing on top of one hides it.
        expect(shouldAutoContinue({ finishReason: 'error', toolCalls: 0, toolResults: 0 })).toBe(false);
    });

    it('does not continue an unfamiliar reason with no tool calls at all', () => {
        // Nothing suggests the model was mid-task; a nudge here invents work.
        expect(shouldAutoContinue({ finishReason: 'unknown', toolCalls: 0, toolResults: 0 })).toBe(false);
    });
});
