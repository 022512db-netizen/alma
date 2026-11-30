import { describe, expect, it, vi } from 'vitest';
import { FeishuBot, LarkApiRejectedError, feishuMarkdownPost } from './feishu-bot';

// A bot without a lark-cli consumer: only the send path and a fake `api`.
function botWithApi(api: ReturnType<typeof vi.fn>) {
    const bot = Object.create(FeishuBot.prototype) as FeishuBot;
    Object.assign(bot, {
        api,
        log: vi.fn(),
        logTag: '[FeishuBot]',
        addToGroupHistory: vi.fn(),
        saveState: vi.fn(),
        lastBotReplyTime: new Map(),
    });
    return bot;
}

describe('FeishuBot.sendMessageWithOutcome', () => {
    it('reports sent with the message id', async () => {
        const api = vi.fn(async () => ({ message_id: 'om_1' }));
        expect(await botWithApi(api).sendMessageWithOutcome('oc_1', 'hi')).toEqual({ messageId: 'om_1', delivery: 'sent' });
    });

    it('reports sent even when the response carries no message id', async () => {
        const api = vi.fn(async () => null);
        expect(await botWithApi(api).sendMessageWithOutcome('oc_1', 'hi')).toEqual({ messageId: null, delivery: 'sent' });
    });

    it('reports failed only when Feishu rejected the request', async () => {
        // the post, then the text it falls back to
        const api = vi.fn().mockRejectedValue(new LarkApiRejectedError('API error 230002'));
        expect((await botWithApi(api).sendMessageWithOutcome('oc_1', 'hi')).delivery).toBe('failed');
        expect(api.mock.calls.map(c => c[2].data.msg_type)).toEqual(['post', 'text']);
    });

    it('reports unknown after a timeout, since the message may already be delivered', async () => {
        const api = vi.fn().mockRejectedValueOnce(new Error('lark-cli api POST exited -1: [timeout]'));
        expect((await botWithApi(api).sendMessageWithOutcome('oc_1', 'hi')).delivery).toBe('unknown');
    });

    it('reports unknown when a later chunk fails after the first was delivered', async () => {
        const api = vi.fn().mockResolvedValueOnce({ message_id: 'om_1' }).mockRejectedValue(new LarkApiRejectedError('rate limited'));
        const outcome = await botWithApi(api).sendMessageWithOutcome('oc_1', 'a'.repeat(25_000));
        expect(outcome).toEqual({ messageId: 'om_1', delivery: 'unknown' });
    });
});

// go-bridge(fs ledger): with Go keeping the group ledger, the bot's writes
// and reads go through it, in order, and nothing is kept or saved here.
describe('FeishuBot with the Go ledger', () => {
    function goBot(api: ReturnType<typeof vi.fn>, ledger: ReturnType<typeof vi.fn>) {
        const bot = Object.create(FeishuBot.prototype) as FeishuBot;
        Object.assign(bot, {
            api,
            log: vi.fn(),
            logTag: '[FeishuBot]',
            saveState: vi.fn(),
            groupHistory: new Map(),
            lastBotReplyTime: new Map(),
            skippedMessages: new Map([['oc_s', [{ from: 'x', text: 'y', isBot: false, timestamp: 1 }]]]),
            goLedger: ledger,
            ledgerChain: Promise.resolve(),
        });
        return bot;
    }

    it('books a send and a history line in Go, and reads the view back', async () => {
        const calls: string[] = [];
        const ledger = vi.fn(async (call: string, args: Record<string, unknown>) => {
            calls.push(`${call} ${JSON.stringify(args)}`);
            if (call === 'view') return { history: [['oc_1', [{ from: 'Alma', text: 'hi', isBot: true, timestamp: 5 }]]], lastBotReply: [['oc_1', 5]] };
            return true;
        });
        const bot = goBot(
            vi.fn(async () => ({ message_id: 'om_1' })),
            ledger
        );
        expect(await bot.sendMessageWithOutcome('oc_1', 'x'.repeat(300))).toEqual({ messageId: 'om_1', delivery: 'sent' });
        bot.addToGroupHistory('oc_1', 'u', 'y'.repeat(600), false, undefined, 'ou_1', 'om_in');
        expect((await bot.getRecentGroupMessages('oc_1', 5)).map(m => m.text)).toEqual(['hi']);
        const status = await bot.getGroupChatStatus();
        expect(status.map(s => [s.chatId, s.skippedCount, s.lastBotReply])).toEqual([
            ['oc_1', 0, 5],
            ['oc_s', 1, null],
        ]);
        expect(calls).toEqual([
            `reply ${JSON.stringify({ chatId: 'oc_1', text: 'x'.repeat(200), messageId: 'om_1' })}`,
            `add ${JSON.stringify({ chatId: 'oc_1', from: 'u', text: 'y'.repeat(500), isBot: false, messageId: 'om_in', userId: 'ou_1' })}`,
            `view ${JSON.stringify({ chatId: 'oc_1' })}`,
            'view {}',
        ]);
        expect((bot as unknown as { saveState: ReturnType<typeof vi.fn> }).saveState).not.toHaveBeenCalled();
        expect((bot as unknown as { groupHistory: Map<string, unknown> }).groupHistory.size).toBe(0);
    });
});

// A topic's image or file is a reply to a message in it (`+messages-reply
// --reply-in-thread` is not needed: replying to a topic message stays in the
// topic); without a target it is sent to the chat as before.
describe('FeishuBot.sendPhoto / sendFile', () => {
    function botWithShortcut() {
        const shortcut = vi.fn(async (_args: string[], _opts?: unknown) => ({ message_id: 'om_f' }));
        const api = vi.fn(async () => ({ message_id: 'om_c' }));
        const bot = botWithApi(api);
        Object.assign(bot, { shortcut });
        return { bot, shortcut, api };
    }

    it('replies to the topic message when given one', async () => {
        const { bot, shortcut } = botWithShortcut();
        await bot.sendPhoto('oc_1', '/tmp/x/chart.png', undefined, 'om_u', true);
        await bot.sendFile('oc_1', '/tmp/x/table.xlsx', undefined, 'om_u', true);
        expect(shortcut.mock.calls[0][0]).toEqual(['im', '+messages-reply', '--message-id', 'om_u', '--reply-in-thread', '--image', 'chart.png', '--as', 'bot']);
        expect(shortcut.mock.calls[1][0]).toEqual(['im', '+messages-reply', '--message-id', 'om_u', '--reply-in-thread', '--file', 'table.xlsx', '--as', 'bot']);
        expect(shortcut.mock.calls[0][1]).toEqual({ cwd: '/tmp/x' });
    });

    it('sends to the chat without a target', async () => {
        const { bot, shortcut } = botWithShortcut();
        await bot.sendFile('oc_1', '/tmp/x/table.xlsx');
        expect(shortcut.mock.calls[0][0]).toEqual(['im', '+messages-send', '--chat-id', 'oc_1', '--file', 'table.xlsx', '--as', 'bot']);
    });
});

describe('feishuMarkdownPost', () => {
    it('sends Markdown as a post Feishu renders, a heading as a bold line', async () => {
        const api = vi.fn().mockResolvedValue({ message_id: 'om_1' });
        await botWithApi(api).sendMessageWithOutcome('oc_1', '## Plan\n- **one**\n```sh\n# not a heading\n```');
        expect(api.mock.calls[0][2].data.msg_type).toBe('post');
        expect(JSON.parse(api.mock.calls[0][2].data.content)).toEqual({
            zh_cn: { content: [[{ tag: 'md', text: '**Plan**\n- **one**\n```sh\n# not a heading\n```' }]] },
        });
    });

    it('sends as text when the post is refused or too big', async () => {
        const api = vi.fn().mockRejectedValueOnce(new LarkApiRejectedError('API error 230001')).mockResolvedValue({ message_id: 'om_2' });
        expect(await botWithApi(api).sendMessageWithOutcome('oc_1', '`x`')).toEqual({ messageId: 'om_2', delivery: 'sent' });
        expect(api.mock.calls[1][2].data).toEqual({ receive_id: 'oc_1', msg_type: 'text', content: JSON.stringify({ text: '`x`' }) });
        expect(feishuMarkdownPost('中'.repeat(10_000))).toBeNull();
    });
});
