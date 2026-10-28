import { describe, expect, it } from 'vitest';
import { promoteTrailingReasoningToAnswer } from './trailingReasoningAnswer';

const tool = { type: 'tool-Bash', toolCallId: 't1', state: 'output-available' };

describe('promoteTrailingReasoningToAnswer', () => {
    it('turns trailing reasoning into the answer when the turn has no answer text', () => {
        const parts = [
            { type: 'reasoning', text: 'plan' },
            tool,
            { type: 'step-start' },
            { type: 'reasoning', text: ' R2 cost is $0.00 ' },
            { type: 'text', text: '' },
        ];
        const out = promoteTrailingReasoningToAnswer(parts);
        expect(out[3]).toEqual({ type: 'text', text: 'R2 cost is $0.00' });
        expect(out[0]).toBe(parts[0]);
    });

    it('leaves a turn with answer text alone', () => {
        const withAnswerAfterTool = [tool, { type: 'text', text: 'answer' }, { type: 'reasoning', text: 'afterthought' }];
        expect(promoteTrailingReasoningToAnswer(withAnswerAfterTool)).toBe(withAnswerAfterTool);
        const endsWithText = [
            { type: 'reasoning', text: 'think' },
            { type: 'text', text: 'answer' },
        ];
        expect(promoteTrailingReasoningToAnswer(endsWithText)).toBe(endsWithText);
    });

    it('leaves turns ending in a tool call or empty reasoning alone', () => {
        const endsWithTool = [{ type: 'reasoning', text: 'think' }, tool];
        expect(promoteTrailingReasoningToAnswer(endsWithTool)).toBe(endsWithTool);
        const emptyReasoning = [tool, { type: 'reasoning', text: '  ' }];
        expect(promoteTrailingReasoningToAnswer(emptyReasoning)).toBe(emptyReasoning);
    });

    it('promotes when the only text comes before the last tool call', () => {
        const parts = [{ type: 'text', text: 'checking now' }, tool, { type: 'reasoning', text: 'final answer' }];
        expect(promoteTrailingReasoningToAnswer(parts)[2]).toEqual({ type: 'text', text: 'final answer' });
    });
});
