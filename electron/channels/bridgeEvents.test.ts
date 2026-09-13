import { describe, expect, it } from 'vitest';
import { isBridgeRecord, toBridgeMessageDelta } from './bridgeEvents';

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
