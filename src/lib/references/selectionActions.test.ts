import { describe, expect, it } from 'vitest';
import { quickAskMessage } from './selectionActions';

describe('quickAskMessage', () => {
    it('sends the prompt with the selection quoted under it', () => {
        expect(quickAskMessage('Explain this', 'foo bar')).toBe('Explain this\n\n> foo bar');
    });

    it('quotes every line of a multi-line selection and trims the edges', () => {
        expect(quickAskMessage('  What does this mean ', '\n  const a = 1;\n  const b = 2;\n')).toBe('What does this mean\n\n> const a = 1;\n>   const b = 2;');
    });
});
