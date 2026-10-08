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
