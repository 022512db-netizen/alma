import { describe, expect, it, vi } from 'vitest';
import { FeishuBot, LarkApiRejectedError } from './feishu-bot';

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
        const api = vi.fn().mockRejectedValueOnce(new LarkApiRejectedError('API error 230002'));
        expect((await botWithApi(api).sendMessageWithOutcome('oc_1', 'hi')).delivery).toBe('failed');
    });

    it('reports unknown after a timeout, since the message may already be delivered', async () => {
        const api = vi.fn().mockRejectedValueOnce(new Error('lark-cli api POST exited -1: [timeout]'));
        expect((await botWithApi(api).sendMessageWithOutcome('oc_1', 'hi')).delivery).toBe('unknown');
    });

    it('reports unknown when a later chunk fails after the first was delivered', async () => {
        const api = vi.fn().mockResolvedValueOnce({ message_id: 'om_1' }).mockRejectedValueOnce(new LarkApiRejectedError('rate limited'));
        const outcome = await botWithApi(api).sendMessageWithOutcome('oc_1', 'a'.repeat(25_000));
        expect(outcome).toEqual({ messageId: 'om_1', delivery: 'unknown' });
    });
});
