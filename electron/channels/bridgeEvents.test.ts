import { describe, expect, it } from 'vitest';
import { isBridgeRecord, summarizeBridgeError, toBridgeMessageDelta } from './bridgeEvents';

describe('bridge delivery event decoding', () => {
    it.each([null, undefined, [], 'text', 42, false])('rejects non-object deltas %s', value => {
        expect(isBridgeRecord(value)).toBe(false);
        expect(toBridgeMessageDelta(value)).toBeNull();
    });
    it('preserves Unicode text, leading characters, quotes and newlines exactly', () => {
        const text = ' 第一字\n"原始回复" 🙂';
        expect(toBridgeMessageDelta({ type: 'text_append', partType: 'text', text })?.text).toBe(text);
        expect(toBridgeMessageDelta({ type: 'part_add', part: { type: 'text', text } })?.part?.text).toBe(text);
    });
    it('does not turn malformed payloads into undefined or object text', () => {
        const delta = toBridgeMessageDelta({ type: 'text_append', text: { secret: 'not chat text' }, part: ['invalid'] });
        expect(delta?.text).toBeUndefined();
        expect(delta?.part).toBeUndefined();
    });
    it('retains both legacy and canonical tool names used for progress', () => {
        expect(
            toBridgeMessageDelta({ type: 'part_add', part: { type: 'tool-invocation', toolInvocation: { toolName: 'Bash' } } })?.part?.toolInvocation?.toolName
        ).toBe('Bash');
        expect(toBridgeMessageDelta({ type: 'part_add', part: { type: 'tool-Bash', toolName: 'Bash' } })?.part?.toolName).toBe('Bash');
    });
});

describe('summarizeBridgeError', () => {
    it('keeps only a short first line of a huge error dump', () => {
        const raw = `Error: AI_RetryError: Failed after 3 attempts\n    at stack\nrequestBody: ${'x'.repeat(145_000)}`;
        expect(summarizeBridgeError(raw)).toBe('AI_RetryError: Failed after 3 attempts');
        expect(summarizeBridgeError('y'.repeat(5000)).length).toBe(301);
    });
    it('falls back when there is no error text', () => {
        expect(summarizeBridgeError(undefined)).toBe('Generation failed');
        expect(summarizeBridgeError('\n  \n')).toBe('Generation failed');
    });
});
