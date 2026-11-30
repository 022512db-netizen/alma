/* eslint-disable @typescript-eslint/no-explicit-any */
import { describe, expect, it, vi } from 'vitest';
import { FeishuBot, feishuMappingUserId, feishuTopicId } from './feishu-bot';

// Concurrent topics in one Feishu group used to share one Alma thread (the
// whole group mapped to 'group'), so each topic's turns read the others'.

describe('feishuMappingUserId', () => {
    it('keys a DM by its user', () => {
        expect(feishuMappingUserId(false, 'ou_1', 'omt_1')).toBe('ou_1');
    });

    it('keys a plain group message by the group, as before', () => {
        expect(feishuMappingUserId(true, 'ou_1')).toBe('group');
        expect(feishuMappingUserId(true, 'ou_2', undefined)).toBe('group');
    });

    it('keys each group topic apart, whoever writes in it', () => {
        const a = feishuMappingUserId(true, 'ou_1', 'omt_a');
        expect(a).toBe(feishuMappingUserId(true, 'ou_2', 'omt_a'));
        expect(a).not.toBe(feishuMappingUserId(true, 'ou_1', 'omt_b'));
        expect(a).not.toBe('group');
    });
});

describe('feishuTopicId', () => {
    it('is the thread_id, and nothing for a quote reply outside a topic', () => {
        expect(feishuTopicId({ thread_id: 'omt_1' })).toBe('omt_1');
        expect(feishuTopicId({ thread_id: '' })).toBeUndefined();
        expect(feishuTopicId({ root_id: 'om_1', parent_id: 'om_1' } as never)).toBeUndefined();
        expect(feishuTopicId(undefined)).toBeUndefined();
    });
});

function botCapturing() {
    const onMessage = vi.fn();
    const bot = Object.create(FeishuBot.prototype) as FeishuBot;
    Object.assign(bot, {
        onMessage,
        onCommand: vi.fn(),
        log: vi.fn(),
        logTag: '[FeishuBot]',
        botOpenId: 'ou_bot',
        groupHistory: new Map(),
        skippedMessages: new Map(),
        addToGroupHistory: vi.fn(),
    });
    return { bot, onMessage };
}

const groupEvent = (extra: Record<string, unknown>) => ({
    sender: { sender_type: 'user', sender_id: { open_id: 'ou_1' } },
    message: {
        message_id: 'om_9',
        chat_id: 'oc_1',
        chat_type: 'group',
        message_type: 'text',
        content: JSON.stringify({ text: '@_user_1 hello' }),
        mentions: [{ key: '@_user_1', id: { open_id: 'ou_bot' }, name: 'Alma' }],
        ...extra,
    },
});

describe('FeishuBot message topic', () => {
    const handle = (bot: FeishuBot, ev: unknown) => (bot as unknown as { handleMessageEvent(e: unknown): Promise<void> }).handleMessageEvent(ev);

    it('hands on the topic of a group message written in one', async () => {
        const { bot, onMessage } = botCapturing();
        await handle(bot, groupEvent({ thread_id: 'omt_a', root_id: 'om_1', parent_id: 'om_1' }));
        expect(onMessage).toHaveBeenCalledTimes(1);
        expect(onMessage.mock.calls[0][8]).toBe('omt_a');
    });

    it('hands on no topic for a plain group message or a quote reply', async () => {
        const { bot, onMessage } = botCapturing();
        await handle(bot, groupEvent({}));
        await handle(bot, groupEvent({ message_id: 'om_10', root_id: 'om_1', parent_id: 'om_1' }));
        expect(onMessage.mock.calls.map(c => c[8])).toEqual([undefined, undefined]);
    });
});

describe('FeishuBot.sendMessageWithOutcome in a topic', () => {
    function botWithApi(api: ReturnType<typeof vi.fn>) {
        const bot = Object.create(FeishuBot.prototype) as FeishuBot;
        Object.assign(bot, { api, log: vi.fn(), logTag: '[FeishuBot]', addToGroupHistory: vi.fn(), saveState: vi.fn(), lastBotReplyTime: new Map() });
        return bot;
    }

    it('sends every chunk as a reply, so none lands outside the topic', async () => {
        const api = vi.fn(async (_method: string, _path: string, _body?: unknown) => ({ message_id: 'om_r' }));
        await botWithApi(api).sendMessageWithOutcome('oc_1', 'a'.repeat(25_000), 'om_9', true);
        expect(api.mock.calls.length).toBeGreaterThan(1);
        for (const call of api.mock.calls) expect(call[1]).toBe('/open-apis/im/v1/messages/om_9/reply');
    });

    it('replies in the thread, and tells the topic it landed in', async () => {
        const api = vi.fn(async (_method: string, _path: string, _body?: unknown) => ({ message_id: 'om_r', thread_id: 'omt_7' }));
        const outcome = await botWithApi(api).sendMessageWithOutcome('oc_1', 'hi', 'om_9', true);
        expect((api.mock.calls[0][2] as any).data.reply_in_thread).toBe(true);
        expect(outcome).toEqual({ messageId: 'om_r', delivery: 'sent', threadId: 'omt_7' });
    });

    it('outside a topic, only the first chunk is a reply', async () => {
        const api = vi.fn(async (_method: string, _path: string, _body?: unknown) => ({ message_id: 'om_r' }));
        await botWithApi(api).sendMessageWithOutcome('oc_1', 'a'.repeat(25_000), 'om_9');
        expect(api.mock.calls[0][1]).toBe('/open-apis/im/v1/messages/om_9/reply');
        expect(api.mock.calls[1][1]).toBe('/open-apis/im/v1/messages');
        expect((api.mock.calls[0][2] as any).data.reply_in_thread).toBeUndefined();
    });
});
