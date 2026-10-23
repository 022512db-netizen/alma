import { describe, expect, it } from 'vitest';
import { getAssistantResponseText, hasExecutedToolWork, hasUserVisibleAssistantOutput } from './assistantOutput';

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

describe('getAssistantResponseText', () => {
    it('falls back to the AttemptCompletion result when there is no text part', () => {
        expect(
            getAssistantResponseText({
                parts: [{ type: 'tool-AttemptCompletion', state: 'input-available', input: { result: 'Time to stretch' } } as never],
            })
        ).toBe('Time to stretch');
    });

    it('appends the completion result after interim text, without duplicating it', () => {
        const completion = { type: 'tool-AttemptCompletion', state: 'output-available', input: { result: 'Done' }, output: { result: 'Done' } } as never;
        expect(getAssistantResponseText({ parts: [{ type: 'text', text: 'Checking' } as never, completion] })).toBe('Checking\n\nDone');
        expect(getAssistantResponseText({ parts: [{ type: 'text', text: 'All Done' } as never, completion] })).toBe('All Done');
    });
});

describe('hasExecutedToolWork', () => {
    it('counts tools that came back with a result or an error', () => {
        expect(hasExecutedToolWork({ parts: [{ type: 'tool-Bash', state: 'output-available', output: 'ok' } as never] })).toBe(true);
        expect(hasExecutedToolWork({ parts: [{ type: 'dynamic-tool', state: 'output-error', errorText: 'x' } as never] })).toBe(true);
    });

    it('ignores reasoning and tool calls that never ran', () => {
        expect(hasExecutedToolWork({ parts: [{ type: 'reasoning', text: 'hmm' } as never] })).toBe(false);
        expect(hasExecutedToolWork({ parts: [{ type: 'tool-Bash', state: 'input-available', input: {} } as never] })).toBe(false);
        expect(hasExecutedToolWork(null)).toBe(false);
    });
});
