import { describe, expect, it } from 'vitest';
import { DICTATION_POLISH_MAX_CHARS, dictationPolishInput, dictationPolishOutput } from './dictationPolish';

describe('dictationPolishInput', () => {
    it('takes trimmed text and refuses nothing', () => {
        expect(dictationPolishInput({ text: '  嗯 明天提醒我  ' })).toBe('嗯 明天提醒我');
        expect(dictationPolishInput({ text: '   ' })).toBeNull();
        expect(dictationPolishInput({})).toBeNull();
        expect(dictationPolishInput(null)).toBeNull();
        expect(dictationPolishInput({ text: 3 })).toBeNull();
    });
    it('caps very long text', () => {
        expect(dictationPolishInput({ text: 'a'.repeat(DICTATION_POLISH_MAX_CHARS + 10) })!.length).toBe(DICTATION_POLISH_MAX_CHARS);
    });
});

describe('dictationPolishOutput', () => {
    it('unwraps quotes and fences the model added', () => {
        expect(dictationPolishOutput('"Remind me tomorrow."', 'um remind me tomorrow')).toBe('Remind me tomorrow.');
        expect(dictationPolishOutput('“明天提醒我。”', '明天 提醒我')).toBe('明天提醒我。');
        expect(dictationPolishOutput('「明天提醒我。」', '明天 提醒我')).toBe('明天提醒我。');
        expect(dictationPolishOutput('```\nHello there.\n```', 'hello there')).toBe('Hello there.');
    });
    it('keeps quotes the speaker said', () => {
        expect(dictationPolishOutput('"Quoted" is fine', '"quoted" is fine')).toBe('"Quoted" is fine');
        expect(dictationPolishOutput('"Hi," he said, "bye"', '"hi" he said "bye"')).toBe('"Hi," he said, "bye"');
    });
    it('falls back to what was said when the answer is empty', () => {
        expect(dictationPolishOutput('  ', 'keep me')).toBe('keep me');
    });
});
