import { beforeEach, describe, expect, it, vi } from 'vitest';

const { networkFetch } = vi.hoisted(() => ({ networkFetch: vi.fn() }));
vi.mock('../network', () => ({ networkFetch }));
vi.mock('../database-sqlite', () => ({ databaseService: {} }));
vi.mock('../ai-model', () => ({ getAIModelByProviderId: vi.fn() }));
// Never read the user's persisted Telegram state during this fixture.
vi.mock('fs', () => ({ existsSync: () => false }));

import { TelegramBot } from './telegram-bot';

describe('Telegram voice upload byte and routing boundary', () => {
    beforeEach(() => networkFetch.mockReset());

    it('uploads only the Buffer view, preserving caption and forum topic', async () => {
        const bot = new TelegramBot('fixture-token', { onMessage: vi.fn(), onCommand: vi.fn() });
        const action = vi.spyOn(bot, 'sendChatAction').mockResolvedValue(undefined);
        const backing = Uint8Array.from([99, 79, 103, 103, 83, 88]);
        const audio = Buffer.from(backing.buffer, 1, 4);
        networkFetch.mockResolvedValue(new Response(JSON.stringify({ ok: true, result: { message_id: 123 } })));

        expect(await bot.sendVoice(-100123, audio, 'fixture caption', 42)).toBe(123);
        expect(action).toHaveBeenCalledWith(-100123, 'upload_voice', 42);
        const [url, init] = networkFetch.mock.calls[0];
        expect(url).toBe('https://api.telegram.org/botfixture-token/sendVoice');
        expect(init.method).toBe('POST');
        expect(init.body).toBeInstanceOf(FormData);
        const form = init.body as FormData;
        expect(form.get('chat_id')).toBe('-100123');
        expect(form.get('caption')).toBe('fixture caption');
        expect(form.get('message_thread_id')).toBe('42');
        const voice = form.get('voice');
        expect(voice).toBeInstanceOf(Blob);
        if (!(voice instanceof Blob)) throw new Error('Voice file missing');
        expect(voice.type).toBe('audio/ogg');
        expect(Array.from(new Uint8Array(await voice.arrayBuffer()))).toEqual([79, 103, 103, 83]);
    });

    it('does not invent a message receipt when Telegram rejects the upload', async () => {
        const bot = new TelegramBot('fixture-token', { onMessage: vi.fn(), onCommand: vi.fn() });
        vi.spyOn(bot, 'sendChatAction').mockResolvedValue(undefined);
        networkFetch.mockResolvedValue(new Response(JSON.stringify({ ok: false, description: 'fixture rejection' })));
        expect(await bot.sendVoice(123, Buffer.from('OggS'))).toBeNull();
    });
});
