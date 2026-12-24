/* eslint-disable @typescript-eslint/no-explicit-any */
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    messages: vi.fn(),
    thread: vi.fn(),
    mapping: vi.fn(),
}));
vi.mock('./weixin-bot', () => ({ WeixinBot: class {} }));
vi.mock('./channel-mapping', () => ({ channelMappingService: {}, getWorkspaceIdForChannel: vi.fn() }));
vi.mock('../database-sqlite', () => ({
    databaseService: {
        getMessagesByThreadId: mocks.messages,
        getThreadById: mocks.thread,
        getSqlite: () => ({
            // No thread here is a /continue-attached desktop thread.
            prepare: (sql: string) => ({ get: (threadId: string) => (sql.includes('attached = 1') ? undefined : mocks.mapping(threadId)) }),
        }),
    },
}));

import { WeixinBridge, weixinBackgroundPost } from './weixin-bridge';

const answer = (id: string, text: string, extra: Record<string, unknown> = {}) => ({
    id,
    message: { role: 'assistant', parts: [{ type: 'text', text }] },
    ...extra,
});

function fixture() {
    const bridge = new WeixinBridge({ enabled: false } as never, 1);
    const bot = { sendReply: vi.fn(async () => {}), sendTextMessage: vi.fn(async () => {}) };
    (bridge as any).bot = bot;
    (bridge as any).ws = { send: vi.fn() };
    const frame = async (type: string, data: Record<string, unknown>) => {
        (bridge as any).handleWsMessage({ type, data });
        await new Promise(r => setTimeout(r, 0));
    };
    return { bridge, bot, frame };
}

describe('WeixinBridge: replies no WeChat message waits for', () => {
    beforeEach(() => {
        mocks.mapping.mockImplementation((tid: string) => (tid === 't1' ? { external_chat_id: 'wx-user' } : undefined));
        mocks.thread.mockReturnValue({ id: 't1', isGenerating: false });
        mocks.messages.mockReturnValue([]);
    });

    it("sends a bound thread's turn that no WeChat message started (startup recovery, desktop), once", async () => {
        const { bot, frame } = fixture();
        mocks.messages.mockReturnValue([answer('a1', 'Recovered answer.')]);
        await frame('generation_completed', { threadId: 't1', assistantMessageId: 'a1' });
        await frame('generation_completed', { threadId: 't1', assistantMessageId: 'a1' });
        expect(bot.sendReply).toHaveBeenCalledTimes(1);
        expect(bot.sendReply).toHaveBeenCalledWith('wx-user', expect.objectContaining({ text: 'Recovered answer.' }));
    });

    it('sends nothing for NO_REPLY', async () => {
        const { bot, frame } = fixture();
        mocks.messages.mockReturnValue([answer('a1', 'NO_REPLY')]);
        await frame('generation_completed', { threadId: 't1', assistantMessageId: 'a1' });
        expect(bot.sendReply.mock.calls.every(c => !(c as any[])[1]?.text)).toBe(true);
    });

    it("leaves threads that aren't bound to WeChat alone", async () => {
        const { bot, frame } = fixture();
        mocks.messages.mockReturnValue([answer('a1', 'x')]);
        await frame('generation_completed', { threadId: 't-other', assistantMessageId: 'a1' });
        await frame('message_added', { threadId: 't-other', ...answer('n1', 'notice') });
        expect(bot.sendReply).not.toHaveBeenCalled();
    });

    it("forwards a routine's result or a notice written into the bound thread", async () => {
        const { bot, frame } = fixture();
        mocks.messages.mockReturnValue([answer('n1', 'Routine result.')]);
        await frame('message_added', { threadId: 't1', ...answer('n1', 'Routine result.') });
        expect(bot.sendReply).toHaveBeenCalledWith('wx-user', expect.objectContaining({ text: 'Routine result.' }));
        // Its broadcast again (another window): not twice.
        await frame('message_added', { threadId: 't1', ...answer('n1', 'Routine result.') });
        expect(bot.sendReply).toHaveBeenCalledTimes(1);
    });

    it("a turn's first row is not forwarded: the completion sends the answer", async () => {
        const { bot, frame } = fixture();
        mocks.thread.mockReturnValue({ id: 't1', isGenerating: true });
        await frame('message_added', { threadId: 't1', ...answer('a2', 'partial') });
        expect(bot.sendReply).not.toHaveBeenCalled();
        mocks.thread.mockReturnValue({ id: 't1', isGenerating: false });
        mocks.messages.mockReturnValue([answer('a2', 'Full answer.')]);
        await frame('generation_completed', { threadId: 't1', assistantMessageId: 'a2' });
        expect(bot.sendReply).toHaveBeenCalledTimes(1);
        expect(bot.sendReply).toHaveBeenCalledWith('wx-user', expect.objectContaining({ text: 'Full answer.' }));
    });

    it('a completion right after /stop is not sent', async () => {
        const { bridge, bot, frame } = fixture();
        (bridge as any).stoppedAt.set('t1', Date.now());
        mocks.messages.mockReturnValue([answer('a3', 'cut short')]);
        await frame('generation_completed', { threadId: 't1', assistantMessageId: 'a3' });
        expect(bot.sendReply).not.toHaveBeenCalled();
    });

    it('reads background posts', () => {
        expect(weixinBackgroundPost(answer('m', 'x'))).toEqual({ id: 'm', personal: false });
        expect(weixinBackgroundPost(answer('m', 'x', { metadata: { personal: { type: 'routine' } } }))).toEqual({ id: 'm', personal: true });
        expect(weixinBackgroundPost({ id: 'm', message: { role: 'assistant', parts: [{ type: 'text', text: 'x', state: 'streaming' }] } })).toBeUndefined();
        expect(weixinBackgroundPost({ id: 'm', message: { role: 'assistant', parts: [{ type: 'tool-Bash' }, { type: 'text', text: 'x' }] } })).toBeUndefined();
        expect(weixinBackgroundPost({ id: 'm', message: { role: 'user', parts: [{ type: 'text', text: 'x' }] } })).toBeUndefined();
        expect(
            weixinBackgroundPost({ id: 'sub', parentToolCallId: 'tc_1', message: { role: 'assistant', parts: [{ type: 'text', text: 'sub' }] } })
        ).toBeUndefined();
    });

    it('ignores subagent rows on message_added and generation_completed fallback', async () => {
        const { bot, frame } = fixture();
        await frame('message_added', {
            threadId: 't1',
            id: 'sub1',
            parentToolCallId: 'tc_1',
            message: { role: 'assistant', parts: [{ type: 'text', text: 'Subagent trace' }] },
        });
        expect(bot.sendReply).not.toHaveBeenCalled();
        mocks.messages.mockReturnValue([
            {
                id: 'a1',
                message: {
                    role: 'assistant',
                    parts: [
                        { type: 'text', text: 'Nested subagent', parentToolCallId: 'tc_1' },
                        { type: 'text', text: 'Main WeChat answer.' },
                    ],
                },
            },
            {
                id: 'sub1',
                parentToolCallId: 'tc_1',
                message: { role: 'assistant', parts: [{ type: 'text', text: 'Subagent row' }] },
            },
        ]);
        await frame('generation_completed', { threadId: 't1', assistantMessageId: 'a1' });
        expect(bot.sendReply).toHaveBeenCalledTimes(1);
        expect(bot.sendReply).toHaveBeenCalledWith('wx-user', expect.objectContaining({ text: 'Main WeChat answer.' }));
    });
});
