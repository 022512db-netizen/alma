import { describe, expect, it } from 'vitest';
import { textOf } from './teamText';

describe('textOf', () => {
    it('falls back to the AttemptCompletion result when an answer has no text part', () => {
        const m = {
            id: 'a',
            role: 'assistant',
            parts: [{ type: 'tool-AttemptCompletion', state: 'output-available', input: {}, output: { result: ' Done. ' } }],
        };
        expect(textOf(m as never)).toBe('Done.');
    });

    it('prefers text parts and leaves member messages alone', () => {
        const answer = {
            id: 'a',
            role: 'assistant',
            parts: [
                { type: 'text', text: 'Hi' },
                { type: 'tool-AttemptCompletion', output: { result: 'Hi' } },
            ],
        };
        expect(textOf(answer as never)).toBe('Hi');
        const member = { id: 'u', role: 'user', parts: [{ type: 'tool-AttemptCompletion', output: { result: 'x' } }] };
        expect(textOf(member as never)).toBe('');
    });
});
