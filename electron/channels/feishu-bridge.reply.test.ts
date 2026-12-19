/* eslint-disable @typescript-eslint/no-explicit-any */
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({ messages: vi.fn(), setActiveThread: vi.fn() }));
vi.mock('./feishu-bot', () => ({
    FeishuBot: class {},
    feishuMappingUserId: (g: boolean, u: string, t?: string) => (g ? (t ? `group:topic:${t}` : 'group') : u),
    feishuNewTopicMappingUserId: (id: string) => `group:msg:${id}`,
}));
vi.mock('./lark-cli-manager', () => ({ getLarkCliManager: vi.fn() }));
vi.mock('./channel-mapping', () => ({ channelMappingService: { setActiveThread: mocks.setActiveThread }, getWorkspaceIdForChannel: vi.fn() }));
vi.mock('../database-sqlite', () => ({ databaseService: { getMessagesByThreadId: mocks.messages, getSettings: () => null } }));
import { FeishuBridge } from './feishu-bridge';

const stored = (...parts: Array<Record<string, unknown>>) => [
    { id: 'u1', message: { role: 'user', parts: [{ type: 'text', text: 'hi' }] } },
    { id: 'a1', message: { role: 'assistant', parts } },
];

// The turn's first row (message_added) carries the first text chunk; the
// deltas follow it. A reply built from the deltas alone lost its opening words.
function fixture() {
    const bridge = new FeishuBridge({ enabled: false } as never, 1);
    const bot = {
        sendMessage: vi.fn(async () => 'm1'),
        sendMessageWithOutcome: vi.fn(async () => ({ delivery: 'sent' })),
        removeReaction: vi.fn(async () => {}),
        sendPhoto: vi.fn(),
        sendFile: vi.fn(),
    };
    const b = bridge as any;
    b.bot = bot;
    b.log = vi.fn();
    b.appendChatLog = vi.fn();
    b.activeGenerations.set('t1', { channelId: 'c1', threadId: 't1', accumulatedText: '', toolStatus: [], completed: false });
    const ws = (type: string, data: Record<string, unknown>) => b.handleWsMessage({ type, data });
    const firstRow = (text: string) =>
        ws('message_added', { id: 'a1', threadId: 't1', message: { id: 'a1', role: 'assistant', parts: [{ type: 'text', text, state: 'streaming' }] } });
    const append = (text: string) => ws('message_delta', { threadId: 't1', messageId: 'a1', deltas: [{ type: 'text_append', partType: 'text', text }] });
    const complete = () => b.handleGenerationCompleted({ threadId: 't1' });
    return { b, bot, ws, firstRow, append, complete };
}

beforeEach(() => mocks.messages.mockReturnValue([]));

describe('Feishu reply assembly', () => {
    it('keeps the first chunk the first row carries', async () => {
        const { b, bot, firstRow, append, complete } = fixture();
        firstRow('Short ');
        append('answer from the mock.');
        expect(b.activeGenerations.get('t1').accumulatedText).toBe('Short answer from the mock.');
        // Nothing stored: the reply is the assembled text.
        await complete();
        expect(bot.sendMessageWithOutcome).toHaveBeenCalledWith('c1', 'Short answer from the mock.', undefined, undefined);
    });

    it('acknowledges a tool call with the whole text, and the reply does not repeat it', async () => {
        const { bot, ws, firstRow, append, complete } = fixture();
        firstRow('Let ');
        append('me check.');
        ws('message_delta', { threadId: 't1', messageId: 'a1', deltas: [{ type: 'part_add', part: { type: 'tool-Bash' } }] });
        expect(bot.sendMessage).toHaveBeenCalledWith('c1', 'Let me check.');
        mocks.messages.mockReturnValue(stored({ type: 'text', text: 'Let me check.' }, { type: 'tool-Bash' }, { type: 'text', text: 'Found it.' }));
        await complete();
        expect(bot.sendMessageWithOutcome).toHaveBeenCalledTimes(1);
        expect(bot.sendMessageWithOutcome).toHaveBeenCalledWith('c1', 'Found it.', undefined, undefined);
    });

    // Attachments in a topic are replies to the user's message, as the text
    // is: sent to the chat they opened a new topic (Discord: smithereens).
    it("sends a topic reply's files into the topic", async () => {
        const { b, bot, firstRow, complete } = fixture();
        const fs = await import('fs');
        const os = await import('os');
        const path = await import('path');
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fsb-'));
        const img = path.join(dir, 'chart.png');
        const xls = path.join(dir, 'table.xlsx');
        fs.writeFileSync(img, 'x');
        fs.writeFileSync(xls, 'x');
        Object.assign(b.activeGenerations.get('t1'), { isGroupChat: true, inTopic: true, userMessageId: 'om_u' });
        firstRow(`Done ${img} and ${xls}`);
        await complete();
        expect(bot.sendMessageWithOutcome).toHaveBeenCalledWith('c1', 'Done and', 'om_u', true);
        expect(bot.sendPhoto).toHaveBeenCalledWith('c1', img, undefined, 'om_u', true);
        expect(bot.sendFile).toHaveBeenCalledWith('c1', xls, undefined, 'om_u', true);
    });
});

describe('Feishu reply in a new topic (replyInThread)', () => {
    it("binds the topic the reply opened to the turn's thread", async () => {
        const { b, bot, firstRow, complete } = fixture();
        Object.assign(b.activeGenerations.get('t1'), { isGroupChat: true, inTopic: true, opensTopic: true, userMessageId: 'om_u' });
        bot.sendMessageWithOutcome.mockResolvedValue({ delivery: 'sent', threadId: 'omt_new' } as never);
        firstRow('Answer.');
        await complete();
        expect(bot.sendMessageWithOutcome).toHaveBeenCalledWith('c1', 'Answer.', 'om_u', true);
        expect(mocks.setActiveThread).toHaveBeenCalledWith(expect.any(String), 'c1', 'group:topic:omt_new', 't1');
    });
});

describe('Feishu subagent reply isolation', () => {
    it('delivers the main assistant reply instead of a newer subagent row (Discord: smithereens)', async () => {
        const { b, bot } = fixture();
        mocks.messages.mockReturnValue([
            { id: 'u1', message: { role: 'user', parts: [{ type: 'text', text: '核对退款路径' }] } },
            {
                id: 'a1',
                message: {
                    role: 'assistant',
                    parts: [
                        { type: 'text', text: '我会把实际退款动作和订单详情文案分开核对。' },
                        { type: 'tool-Task', toolCallId: 'tc_sub_1' },
                        { type: 'text', text: '子代理内部思考', parentToolCallId: 'tc_sub_1' },
                        { type: 'text', text: '有，代码能确认的一类是青春 App / 连锁小程序先支付成功，再异步补建门店收银单。' },
                    ],
                },
            },
            {
                id: 'sub1',
                parentToolCallId: 'tc_sub_1',
                message: { role: 'assistant', parts: [{ type: 'text', text: 'Researcher 内部调研结果：不应直接发给飞书用户' }] },
            },
        ]);
        await b.handleGenerationCompleted({ threadId: 't1', assistantMessageId: 'a1' });
        expect(bot.sendMessageWithOutcome).toHaveBeenCalledTimes(1);
        expect(bot.sendMessageWithOutcome).toHaveBeenCalledWith(
            'c1',
            '我会把实际退款动作和订单详情文案分开核对。\n有，代码能确认的一类是青春 App / 连锁小程序先支付成功，再异步补建门店收银单。',
            undefined,
            undefined
        );
    });

    it('delivers a distinct follow-up assistantMessageId on the same thread within 60s and deduplicates retries', async () => {
        const { b, bot } = fixture();
        b.activeGenerations.delete('t1');
        const sqlite = {
            prepare: (sql: string) => ({ get: () => (sql.includes('attached = 1') ? undefined : { external_chat_id: 'c1', external_user_id: 'u1' }) }),
        };
        const { databaseService } = await import('../database-sqlite');
        (databaseService as any).getSqlite = () => sqlite;
        mocks.messages.mockReturnValue([
            { id: 'a1', message: { role: 'assistant', parts: [{ type: 'text', text: 'First turn answer' }] } },
            { id: 'a2', message: { role: 'assistant', parts: [{ type: 'text', text: 'Background agent follow-up' }] } },
        ]);
        await b.handleGenerationCompleted({ threadId: 't1', assistantMessageId: 'a1' });
        await b.handleGenerationCompleted({ threadId: 't1', assistantMessageId: 'a1' });
        await b.handleGenerationCompleted({ threadId: 't1', assistantMessageId: 'a2' });
        expect(bot.sendMessage).toHaveBeenCalledTimes(2);
        expect(bot.sendMessage).toHaveBeenNthCalledWith(1, 'c1', 'First turn answer');
        expect(bot.sendMessage).toHaveBeenNthCalledWith(2, 'c1', 'Background agent follow-up');
    });

    it('refreshes lastActivity when subagent_message_delta arrives for an active turn', () => {
        const { b, ws } = fixture();
        const gen = b.activeGenerations.get('t1');
        gen.generationTimer = {} as any;
        gen.lastActivity = 1000;
        ws('subagent_message_delta', { context: { threadId: 't1', parentToolCallId: 'tc_sub_1' }, deltas: [] });
        expect(gen.lastActivity).toBeGreaterThan(1000);
    });
});

describe('Feishu group silent reply', () => {
    it.each(['NO_REPLY', '`NO_REPLY`', '**NO_REPLY**', 'SILENT_REPLY'])('suppresses %j without posting to Feishu', async sentinel => {
        const { b, bot, firstRow, complete } = fixture();
        Object.assign(b.activeGenerations.get('t1'), { isGroupChat: true, userMessageId: 'om_u', typingReactionId: 'rx_1' });
        firstRow(sentinel);
        mocks.messages.mockReturnValue(stored({ type: 'text', text: sentinel }));
        await complete();
        expect(bot.sendMessageWithOutcome).not.toHaveBeenCalled();
        expect(bot.sendMessage).not.toHaveBeenCalled();
        expect(bot.removeReaction).toHaveBeenCalledWith('om_u', 'rx_1');
    });

    it('suppresses NO_REPLY before a tool call instead of sending it early', async () => {
        const { b, bot, ws, firstRow, complete } = fixture();
        Object.assign(b.activeGenerations.get('t1'), { isGroupChat: true, userMessageId: 'om_u' });
        firstRow('NO_REPLY');
        ws('message_delta', { threadId: 't1', messageId: 'a1', deltas: [{ type: 'part_add', part: { type: 'tool-Bash' } }] });
        expect(bot.sendMessage).not.toHaveBeenCalled();
        mocks.messages.mockReturnValue(stored({ type: 'text', text: 'NO_REPLY' }, { type: 'tool-Bash' }));
        await complete();
        expect(bot.sendMessageWithOutcome).not.toHaveBeenCalled();
        expect(bot.sendMessage).not.toHaveBeenCalled();
    });

    it('suppresses empty visible reply after notification-only turn without posting', async () => {
        const { b, bot, complete } = fixture();
        Object.assign(b.activeGenerations.get('t1'), { isGroupChat: true, userMessageId: 'om_u', typingReactionId: 'rx_2' });
        mocks.messages.mockReturnValue(stored({ type: 'text', text: '' }));
        await complete();
        expect(bot.sendMessageWithOutcome).not.toHaveBeenCalled();
        expect(bot.sendMessage).not.toHaveBeenCalled();
        expect(bot.removeReaction).toHaveBeenCalledWith('om_u', 'rx_2');
    });

    it('suppresses LLM_EMPTY_STREAM error in group chats while keeping DM and real group errors visible', async () => {
        const { b, bot } = fixture();
        Object.assign(b.activeGenerations.get('t1'), { isGroupChat: true, userMessageId: 'om_u', typingReactionId: 'rx_3' });
        await b.handleGenerationError({ threadId: 't1', error: 'LLM returned empty response after multiple retries. Please try again.' });
        expect(bot.sendMessage).not.toHaveBeenCalled();
        expect(bot.removeReaction).toHaveBeenCalledWith('om_u', 'rx_3');

        b.activeGenerations.set('t2', { channelId: 'c1', threadId: 't2', accumulatedText: '', toolStatus: [], completed: false, isGroupChat: false });
        await b.handleGenerationError({ threadId: 't2', error: 'LLM returned empty response after multiple retries. Please try again.' });
        expect(bot.sendMessage).toHaveBeenCalledWith('c1', expect.stringContaining('LLM returned empty response'));

        b.activeGenerations.set('t3', { channelId: 'c1', threadId: 't3', accumulatedText: '', toolStatus: [], completed: false, isGroupChat: true });
        await b.handleGenerationError({ threadId: 't3', error: 'Error: 401 Unauthorized' });
        expect(bot.sendMessage).toHaveBeenCalledWith('c1', expect.stringContaining('401 Unauthorized'));
    });
});
