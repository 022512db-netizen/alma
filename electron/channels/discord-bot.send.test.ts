/* eslint-disable @typescript-eslint/no-explicit-any */
import { describe, expect, it, vi } from 'vitest';
import { DiscordBot } from './discord-bot';

// A bot without a gateway login: only the send path and a fake channel.
function botWithChannel(send: ReturnType<typeof vi.fn>) {
    const bot = Object.create(DiscordBot.prototype) as DiscordBot;
    Object.assign(bot, {
        client: { channels: { fetch: vi.fn(async () => ({ send })) } },
        addToGroupHistory: vi.fn(),
        saveState: vi.fn(),
        lastBotReplyTime: new Map(),
        botId: 'bot',
    });
    return bot;
}

describe('DiscordBot.sendMessageParts', () => {
    it('sends a 2500-char message as two messages instead of truncating it', async () => {
        let n = 0;
        const send = vi.fn(async (_payload: { content: string; reply?: unknown }) => ({ id: `m${++n}` }));
        const text = 'a'.repeat(2500);
        const ids = await botWithChannel(send).sendMessageParts('c1', text, 'r1');
        expect(ids).toEqual(['m1', 'm2']);
        const sent = send.mock.calls.map(call => call[0]);
        const contents = sent.map(o => o.content);
        expect(contents.join('')).toBe(text);
        expect(contents.every(c => c.length <= 2000)).toBe(true);
        expect(sent[0].reply).toEqual({ messageReference: 'r1' });
        expect(sent[1].reply).toBeUndefined();
    });

    it('reports failure when a later part is rejected', async () => {
        const send = vi.fn().mockResolvedValueOnce({ id: 'm1' }).mockRejectedValueOnce(new Error('rate limited'));
        expect(await botWithChannel(send).sendMessageParts('c1', 'b'.repeat(2500))).toBeNull();
    });
});

// go-bridge(dc ledger): with Go keeping the group ledger, the bot's writes
// and reads go through it, in order, and nothing is kept or saved here.
describe('DiscordBot with the Go ledger', () => {
    it('books a send, a history line and a forget in Go, and reads the view back', async () => {
        const calls: string[] = [];
        const ledger = vi.fn(async (call: string, args: Record<string, unknown>) => {
            calls.push(`${call} ${JSON.stringify(args)}`);
            if (call === 'view') return { history: [['c1', [{ from: 'Alma', text: 'hi', isBot: true, timestamp: 5 }]]], lastBotReply: [['c1', 5]] };
            return true;
        });
        const bot = botWithChannel(vi.fn(async () => ({ id: 'm1' })));
        Object.assign(bot, {
            goLedger: ledger,
            ledgerChain: Promise.resolve(),
            groupHistory: new Map(),
            pendingDetection: new Map(),
            skippedMessages: new Map([['c9', [{ from: 'x', text: 'y', isBot: false, timestamp: 1 }]]]),
            addToGroupHistory: (DiscordBot.prototype as any).addToGroupHistory,
        });
        expect(await bot.sendMessageParts('c1', 'x'.repeat(300))).toEqual(['m1']);
        bot.addToGroupHistory('c1', 'u', 'y'.repeat(600), false, 'uname', 'u1', 'in1');
        (bot as any).forgetMessage('c1', 'in1');
        expect((await bot.getRecentGroupMessages('c1', 5)).map(m => m.text)).toEqual(['hi']);
        const status = await bot.getGroupChatStatus();
        expect(status.map(s => [s.chatId, s.skippedCount, s.lastBotReply])).toEqual([
            ['c1', 0, 5],
            ['c9', 1, null],
        ]);
        await bot.ledgerFence();
        expect(calls).toEqual([
            `reply ${JSON.stringify({ channelId: 'c1', text: 'x'.repeat(200), messageId: 'm1', userId: 'bot' })}`,
            `add ${JSON.stringify({ channelId: 'c1', from: 'u', text: 'y'.repeat(500), isBot: false, messageId: 'in1', username: 'uname', userId: 'u1' })}`,
            `forget ${JSON.stringify({ channelId: 'c1', messageId: 'in1' })}`,
            `view ${JSON.stringify({ channelId: 'c1' })}`,
            'view {}',
        ]);
        expect((bot as any).saveState).not.toHaveBeenCalled();
        expect((bot as any).groupHistory.size).toBe(0);
    });
});
