import { describe, expect, it } from 'vitest';
import { addBridgeDeltaText, addBridgeFrameText, isBridgeRecord, summarizeBridgeError, toBridgeMessageDelta, type BridgeReplyText } from './bridgeEvents';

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

// The turn's first row (message_added) carries the first text chunk and the
// deltas follow it: the reply is the frame's text plus the deltas, each once.
describe('bot reply assembly', () => {
    const firstRow = (id: string, ...texts: string[]) => ({
        id,
        threadId: 't1',
        message: { id, role: 'assistant', parts: [{ type: 'step-start' }, ...texts.map(text => ({ type: 'text', text, state: 'streaming' }))] },
    });
    const append = (gen: BridgeReplyText, id: string, text: string) =>
        addBridgeDeltaText(gen, id, toBridgeMessageDelta({ type: 'text_append', partType: 'text', partIndex: 1, text })!);

    it('keeps the first chunk the first row carries', () => {
        const gen: BridgeReplyText = { accumulatedText: '' };
        addBridgeFrameText(gen, firstRow('a1', 'Short '));
        append(gen, 'a1', 'answer from ');
        append(gen, 'a1', 'the mock.');
        expect(gen.accumulatedText).toBe('Short answer from the mock.');
    });
    it('counts text that came both in a frame and as deltas once', () => {
        const gen: BridgeReplyText = { accumulatedText: '' };
        addBridgeFrameText(gen, firstRow('a1', 'Short '));
        append(gen, 'a1', 'answer.');
        // The same message announced again (a retry or continuation re-sends its row).
        addBridgeFrameText(gen, firstRow('a1', 'Short answer.'));
        addBridgeFrameText(gen, firstRow('a1', 'Short answer. More'));
        append(gen, 'a1', ' text.');
        // An older frame for it adds nothing.
        addBridgeFrameText(gen, firstRow('a1', 'Short '));
        expect(gen.accumulatedText).toBe('Short answer. More text.');
    });
    it('a first row with no text yet leaves the deltas to bring it all', () => {
        const gen: BridgeReplyText = { accumulatedText: '' };
        addBridgeFrameText(gen, firstRow('a1', ''));
        addBridgeDeltaText(gen, 'a1', toBridgeMessageDelta({ type: 'part_add', part: { type: 'text', text: 'All ' } })!);
        append(gen, 'a1', 'deltas.');
        expect(gen.accumulatedText).toBe('All deltas.');
    });
    it('joins text parts as deltas would, and reads no reasoning, user rows or malformed frames', () => {
        const gen: BridgeReplyText = { accumulatedText: '' };
        addBridgeFrameText(gen, { id: 'u1', message: { role: 'user', parts: [{ type: 'text', text: 'question' }] } });
        addBridgeFrameText(gen, { id: 'a0', message: { role: 'assistant', parts: [{ type: 'reasoning', text: 'thinking' }] } });
        addBridgeFrameText(gen, { id: 42, message: { role: 'assistant', parts: [{ type: 'text', text: 'bad id' }] } });
        addBridgeFrameText(gen, null);
        addBridgeFrameText(gen, firstRow('a1', 'One.', 'Two.'));
        expect(gen.accumulatedText).toBe('One.Two.');
    });
    it('a second assistant message in the turn adds its own first chunk', () => {
        const gen: BridgeReplyText = { accumulatedText: '' };
        addBridgeFrameText(gen, firstRow('a1', 'Before '));
        append(gen, 'a1', 'the tool.');
        addBridgeFrameText(gen, firstRow('a2', 'After '));
        append(gen, 'a2', 'it.');
        expect(gen.accumulatedText).toBe('Before the tool.After it.');
    });
});
