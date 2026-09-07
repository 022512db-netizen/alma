import { describe, expect, it } from 'vitest';
import { hasUserVisibleAssistantOutput } from './assistantOutput';

describe('hasUserVisibleAssistantOutput', () => {
    it('rejects a Gemini reasoning-only response', () => {
        expect(
            hasUserVisibleAssistantOutput({
                parts: [{ type: 'reasoning', text: 'I should answer this', state: 'done' } as never],
            })
        ).toBe(false);
    });

    it('does not mistake an ordinary tool trace for the final answer', () => {
        expect(
            hasUserVisibleAssistantOutput({
                parts: [{ type: 'tool-Read', state: 'output-available', output: 'notes' } as never],
            })
        ).toBe(false);
    });

    it.each([
        [{ type: 'text', text: 'Done' }],
        [{ type: 'output_text', text: 'Done' }],
        [{ type: 'tool-AttemptCompletion', state: 'output-available', output: { result: 'Done' } }],
        [{ type: 'file', mediaType: 'image/png', url: 'http://localhost/image.png' }],
    ])('accepts user-visible output %#', part => {
        expect(hasUserVisibleAssistantOutput({ parts: [part as never] })).toBe(true);
    });
});
