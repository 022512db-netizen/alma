import { describe, expect, it } from 'vitest';
import { getCompletionPartText } from './completionResult';

describe('getCompletionPartText', () => {
    it('reads the result of a static AttemptCompletion part', () => {
        expect(getCompletionPartText({ type: 'tool-AttemptCompletion', state: 'output-available', input: { result: '# Done' }, output: {} })).toBe('# Done');
    });

    it('falls back to the output and handles dynamic tool parts', () => {
        expect(
            getCompletionPartText({ type: 'dynamic-tool', toolName: 'AttemptCompletion', state: 'output-available', input: {}, output: { result: 'ok' } })
        ).toBe('ok');
    });

    it('ignores other parts', () => {
        expect(getCompletionPartText({ type: 'text', text: 'hi' })).toBeNull();
        expect(getCompletionPartText({ type: 'tool-Bash', input: { result: 'x' } })).toBeNull();
    });
});
