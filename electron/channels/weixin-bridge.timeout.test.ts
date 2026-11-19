/* eslint-disable @typescript-eslint/no-explicit-any */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({ messages: vi.fn() }));
vi.mock('./weixin-bot', () => ({ WeixinBot: class {} }));
vi.mock('./channel-mapping', () => ({ channelMappingService: {}, getWorkspaceIdForChannel: vi.fn() }));
vi.mock('../database-sqlite', () => ({ databaseService: { getMessagesByThreadId: mocks.messages } }));

import { WeixinBridge, stripSentPrefix } from './weixin-bridge';

const MIN = 60_000;

function fixture() {
    const bridge = new WeixinBridge({ enabled: false } as never, 1);
    const bot = { sendReply: vi.fn(async () => {}), sendTextMessage: vi.fn(async () => {}) };
    const ws = { send: vi.fn() };
    (bridge as any).bot = bot;
    (bridge as any).ws = ws;
    const reply = (bridge as any).generateAndWait('t1', 'wx-user', 'p:m', 'hi') as Promise<{ text?: string }>;
    const delta = (deltas: Array<Record<string, unknown>>) => (bridge as any).handleWsMessage({ type: 'message_delta', data: { threadId: 't1', deltas } });
    const complete = async () => {
        (bridge as any).handleWsMessage({ type: 'generation_completed', data: { threadId: 't1', assistantMessageId: 'a1' } });
        await vi.advanceTimersByTimeAsync(0);
    };
    return { bridge, bot, reply, delta, complete };
}

const stored = (...parts: Array<Record<string, unknown>>) => [
    { id: 'u1', message: { role: 'user', parts: [{ type: 'text', text: 'hi' }] } },
    { id: 'a1', message: { role: 'assistant', parts } },
];

describe('WeixinBridge long turns', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        mocks.messages.mockReturnValue([]);
    });
    afterEach(() => vi.useRealTimers());

    it('keeps waiting past five minutes while the stream is active', async () => {
        const { reply, delta, complete } = fixture();
        let settled = false;
        void reply.then(() => (settled = true));
        delta([{ type: 'part_add', part: { type: 'dynamic-tool', toolName: 'Bash' } }]);
        for (let i = 0; i < 6; i++) {
            await vi.advanceTimersByTimeAsync(4 * MIN);
            delta([{ type: 'tool_output_streaming', text: '.' }]);
        }
        expect(settled).toBe(false);
        mocks.messages.mockReturnValue(stored({ type: 'dynamic-tool', toolName: 'Bash' }, { type: 'text', text: 'done after 24 minutes' }));
        await complete();
        await expect(reply).resolves.toMatchObject({ text: 'done after 24 minutes' });
    });

    it('a quiet turn releases the user, then still delivers the final reply', async () => {
        const { bot, reply, delta, complete } = fixture();
        delta([{ type: 'text_append', partType: 'text', text: 'Let me check.' }]);
        delta([{ type: 'part_add', part: { type: 'tool-Bash' } }]);
        expect(bot.sendTextMessage).toHaveBeenCalledWith('wx-user', 'Let me check.');

        await vi.advanceTimersByTimeAsync(16 * MIN);
        const first = await reply;
        expect(first.text).toContain('还在处理中');

        // The answer lands much later: not dropped, sent directly, early ack not repeated.
        mocks.messages.mockReturnValue(stored({ type: 'text', text: 'Let me check.' }, { type: 'tool-Bash' }, { type: 'text', text: 'Here is the result.' }));
        await vi.advanceTimersByTimeAsync(30 * MIN);
        await complete();
        expect(bot.sendReply).toHaveBeenCalledWith('wx-user', expect.objectContaining({ text: 'Here is the result.' }));
    });

    it('a late error is also delivered rather than swallowed', async () => {
        const { bridge, bot, reply } = fixture();
        await vi.advanceTimersByTimeAsync(6 * MIN);
        await reply;
        (bridge as any).handleWsMessage({ type: 'generation_error', data: { threadId: 't1', error: 'boom' } });
        await vi.advanceTimersByTimeAsync(0);
        expect(bot.sendReply).toHaveBeenCalledWith('wx-user', { text: expect.stringContaining('boom') });
    });

    it('prefers the stored message over a stream that missed text', async () => {
        const { reply, delta, complete } = fixture();
        delta([{ type: 'text_append', partType: 'text', text: 'partial' }]);
        mocks.messages.mockReturnValue(stored({ type: 'text', text: 'partial and the rest' }));
        await complete();
        await expect(reply).resolves.toMatchObject({ text: 'partial and the rest' });
    });

    it('forgets a detached turn that never finishes', async () => {
        const { bridge, reply } = fixture();
        await vi.advanceTimersByTimeAsync(6 * MIN);
        await reply;
        expect((bridge as any).pendingGenerations.size).toBe(1);
        await vi.advanceTimersByTimeAsync(2 * 60 * MIN);
        expect((bridge as any).pendingGenerations.size).toBe(0);
    });
});

describe('WeixinBridge AttemptCompletion replies', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        mocks.messages.mockReturnValue([]);
    });
    afterEach(() => vi.useRealTimers());

    it('delivers the answer a turn hands over through AttemptCompletion', async () => {
        const { reply, delta, complete } = fixture();
        delta([{ type: 'part_add', part: { type: 'tool-AttemptCompletion' } }]);
        mocks.messages.mockReturnValue(stored({ type: 'step-start' }, { type: 'tool-AttemptCompletion', output: { result: 'Final answer.' } }));
        await complete();
        await expect(reply).resolves.toMatchObject({ text: 'Final answer.' });
    });

    it('still delivers it after an early acknowledgment was sent', async () => {
        const { bot, reply, delta, complete } = fixture();
        delta([{ type: 'text_append', partType: 'text', text: 'Let me check.' }]);
        delta([{ type: 'part_add', part: { type: 'tool-Bash' } }]);
        expect(bot.sendTextMessage).toHaveBeenCalledWith('wx-user', 'Let me check.');
        mocks.messages.mockReturnValue(
            stored({ type: 'text', text: 'Let me check.' }, { type: 'tool-Bash' }, { type: 'tool-AttemptCompletion', output: { result: 'Here it is.' } })
        );
        await complete();
        await expect(reply).resolves.toMatchObject({ text: 'Here it is.' });
    });
    it('does not resend the acknowledgment when stored parts join with newlines', async () => {
        const { bot, reply, delta, complete } = fixture();
        delta([{ type: 'text_append', partType: 'text', text: 'Step one.' }]);
        delta([{ type: 'text_append', partType: 'text', text: 'Step two.' }]);
        delta([{ type: 'part_add', part: { type: 'tool-Bash' } }]);
        expect(bot.sendTextMessage).toHaveBeenCalledWith('wx-user', 'Step one.Step two.');
        mocks.messages.mockReturnValue(stored({ type: 'text', text: 'Step one.' }, { type: 'text', text: 'Step two.' }, { type: 'tool-Bash' }));
        await complete();
        expect((await reply).text ?? '').not.toContain('Step one');
    });
});

describe('stripSentPrefix', () => {
    it('ignores whitespace differences in the already-sent prefix', () => {
        expect(stripSentPrefix('A\nB\nC', 'AB')).toBe('C');
        expect(stripSentPrefix('A B', 'AB')).toBe('');
        expect(stripSentPrefix('Other text', 'AB')).toBe('Other text');
    });
});

describe('WeixinBridge reply assembly', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        mocks.messages.mockReturnValue([]);
    });
    afterEach(() => vi.useRealTimers());

    const firstRow = (bridge: any, text: string) =>
        bridge.handleWsMessage({
            type: 'message_added',
            data: { id: 'a1', threadId: 't1', message: { id: 'a1', role: 'assistant', parts: [{ type: 'text', text, state: 'streaming' }] } },
        });

    it('keeps the first chunk the first row carries', async () => {
        const { bridge, reply, delta, complete } = fixture();
        firstRow(bridge, 'Short ');
        delta([{ type: 'text_append', partType: 'text', text: 'answer from the mock.' }]);
        // Nothing stored: the reply is the assembled text.
        await complete();
        await expect(reply).resolves.toMatchObject({ text: 'Short answer from the mock.' });
    });

    it('acknowledges a tool call with the whole text so far', () => {
        const { bridge, bot, delta } = fixture();
        firstRow(bridge, 'Let ');
        delta([{ type: 'text_append', partType: 'text', text: 'me check.' }]);
        delta([{ type: 'part_add', part: { type: 'tool-Bash' } }]);
        expect(bot.sendTextMessage).toHaveBeenCalledWith('wx-user', 'Let me check.');
    });
});
