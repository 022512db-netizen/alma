import { describe, expect, it } from 'vitest';
import {
    getAssistantResponseText,
    getFinalResponseText,
    hasExecutedToolWork,
    hasUserVisibleAssistantOutput,
    isToolSelectionPayloadText,
    routineReplyParts,
} from './assistantOutput';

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

describe('isToolSelectionPayloadText (router output must never be the reply)', () => {
    it.each([
        ['{"tools": [], "reasoning": "用户请求「翻译一下」，属于纯语言任务，且待翻译内容尚未提供。"}'],
        ['{"tools":["WebSearch","WebFetch"]}'],
        ['{"tools": [], "mcpTools": ["srv__x"], "reasoning": "r"}'],
        ['```json\n{"tools": [], "reasoning": "none"}\n```'],
        ['  {"tools": []}  '],
    ])('detects a routing payload %#', text => {
        expect(isToolSelectionPayloadText(text)).toBe(true);
    });

    it.each([
        ['Here is the translation: ...'],
        ['{"tools": [], "answer": "hi"}'],
        ['{"reasoning": "no tools key"}'],
        ['{"tools": "Bash"}'],
        ['{"tools": [1, 2]}'],
        ['Router said {"tools": []} but here is the answer'],
        ['[]'],
        [''],
    ])('leaves real replies alone %#', text => {
        expect(isToolSelectionPayloadText(text)).toBe(false);
    });

    it('applies to the assistant response text', () => {
        const message = { parts: [{ type: 'text', text: '{"tools": [], "reasoning": "x"}' } as never] };
        expect(isToolSelectionPayloadText(getAssistantResponseText(message))).toBe(true);
    });
});

describe('getFinalResponseText', () => {
    const tool = { type: 'tool-Bash', state: 'output-available', input: {}, output: 'x' };
    it('drops narration before the last tool call', () => {
        const parts = [{ type: 'text', text: "I'll check first." }, tool, { type: 'text', text: '(no output)' }];
        expect(getFinalResponseText({ parts } as never)).toBe('(no output)');
    });
    it('falls back to all the text when the turn ends on a tool call', () => {
        const parts = [{ type: 'text', text: 'Done: 3 options.' }, tool];
        expect(getFinalResponseText({ parts } as never)).toBe('Done: 3 options.');
    });
    it('uses the AttemptCompletion result as the final word', () => {
        const parts = [
            { type: 'text', text: 'Working…' },
            { type: 'tool-AttemptCompletion', input: { result: 'All set.' } },
        ];
        expect(getFinalResponseText({ parts } as never)).toBe('All set.');
    });
});

describe('routineReplyParts', () => {
    const card = { type: 'tool-widgetRenderer', toolCallId: 'c', state: 'output-available', input: { title: 't', description: 'd', html: '<b>x</b>' }, output: { rendered: true } };
    it('puts the cards first, then the text, and leaves out an empty text when there are cards', () => {
        expect(routineReplyParts('done', [card])).toEqual([card, { type: 'text', text: 'done' }]);
        expect(routineReplyParts('', [card])).toEqual([card]);
        expect(routineReplyParts('hi', undefined)).toEqual([{ type: 'text', text: 'hi' }]);
        expect(routineReplyParts('', [{ type: 'tool-Bash' }, 'x', null])).toEqual([{ type: 'text', text: '' }]);
    });
});
