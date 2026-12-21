import { describe, expect, it, vi } from 'vitest';

vi.mock('../network', () => ({ networkFetch: vi.fn() }));
vi.mock('../database-sqlite', () => ({ databaseService: {} }));
vi.mock('../ai-model', () => ({ getAIModelByProviderId: vi.fn() }));
// Never read the user's persisted Telegram state or group settings during this fixture.
vi.mock('fs', () => ({ existsSync: () => false, mkdirSync: () => undefined }));

import { TelegramBot, continueWindowMs } from './telegram-bot';

// Discord (Doraemon): the 120 s follow-up window after Alma's group reply is
// group-settings.json continueSeconds; 0 turns it off.
describe('group follow-up window (continueSeconds)', () => {
    it('reads seconds, defaults to 120 s, 0 or less is off', () => {
        expect(continueWindowMs(undefined)).toBe(120_000);
        expect(continueWindowMs(null)).toBe(120_000);
        expect(continueWindowMs('x')).toBe(120_000);
        expect(continueWindowMs(0)).toBe(0);
        expect(continueWindowMs('0')).toBe(0);
        expect(continueWindowMs(-5)).toBe(0);
        expect(continueWindowMs(30)).toBe(30_000);
    });

    const run = async (continueSeconds: number | undefined) => {
        const bot = new TelegramBot('fixture-token', { onMessage: vi.fn(), onCommand: vi.fn() }) as any;
        bot.goDetect = false;
        bot.botId = 1;
        bot.botUsername = 'fixture_bot';
        bot.ledgerView = vi.fn().mockResolvedValue({ lastReply: new Map([[-100, Date.now() - 10_000]]) });
        bot.loadGroupSettings = vi.fn().mockReturnValue(continueSeconds === undefined ? {} : { continueSeconds });
        bot.detectionImages = vi.fn().mockResolvedValue([]);
        const classify = (bot.isDirectedAtBot = vi.fn().mockResolvedValue(false));
        const emit = (bot.emitDetected = vi.fn().mockResolvedValue(undefined));
        bot.pendingDetection.set(-100, [{ senderName: 'u', text: 'lunch?', msg: { message_id: 5, chat: { id: -100 } } }]);
        await bot.processDetectionQueue(-100);
        return { classify, emit };
    };

    it('answers a message 10 s after its reply without asking, by default', async () => {
        const { classify, emit } = await run(undefined);
        expect(classify).not.toHaveBeenCalled();
        expect(emit).toHaveBeenCalledTimes(1);
    });

    it('with continueSeconds 0 the message goes through the directed check', async () => {
        const { classify, emit } = await run(0);
        expect(classify).toHaveBeenCalledTimes(1);
        expect(emit).not.toHaveBeenCalled();
    });

    it('a window shorter than the gap does not count', async () => {
        const { classify } = await run(5);
        expect(classify).toHaveBeenCalledTimes(1);
    });
});
