/* eslint-disable @typescript-eslint/no-explicit-any */
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({ messages: vi.fn() }));
vi.mock('./discord-bot', () => ({ DiscordBot: class {} }));
vi.mock('../database-sqlite', () => ({ databaseService: { getMessagesByThreadId: mocks.messages, getSettings: () => null } }));
vi.mock('./channel-mapping', () => ({ channelMappingService: {}, getWorkspaceIdForChannel: vi.fn() }));
vi.mock('./model-picker-providers', () => ({ listModelPickerProviders: vi.fn(), getModelPickerProvider: vi.fn() }));
vi.mock('./tts-utils', () => ({ shouldSendVoiceReply: vi.fn(), shouldSendVoiceSmart: vi.fn(), textToSpeech: vi.fn() }));
import { DiscordBridge } from './discord-bridge';

const stored = (...parts: Array<Record<string, unknown>>) => [
    { id: 'u1', message: { role: 'user', parts: [{ type: 'text', text: 'hi' }] } },
    { id: 'a1', message: { role: 'assistant', parts } },
];

function fixture(gen: Record<string, unknown> = {}) {
    const bridge = new DiscordBridge({ enabled: false, botToken: '' }, 1);
    const bot = { sendMessageParts: vi.fn(async () => ['m1']), setReaction: vi.fn(async () => {}), sendFile: vi.fn() };
    (bridge as any).bot = bot;
    (bridge as any).appendChatLog = vi.fn();
    (bridge as any).activeGenerations.set('t1', {
        channelId: 'c1',
        threadId: 't1',
        userMessageId: 'q1',
        accumulatedText: '',
        toolStatus: [],
        completed: false,
        earlySentText: '',
        hadToolCalls: true,
        ...gen,
    });
    const complete = () => (bridge as any).handleGenerationCompleted({ threadId: 't1' });
    return { bot, complete };
}

beforeEach(() => mocks.messages.mockReturnValue([]));

describe('Discord final replies', () => {
    it('does not resend the acknowledgment when stored parts join with newlines', async () => {
        const { bot, complete } = fixture({ accumulatedText: 'Step one.Step two.', earlySentText: 'Step one.Step two.' });
        mocks.messages.mockReturnValue(stored({ type: 'text', text: 'Step one.' }, { type: 'text', text: 'Step two.' }, { type: 'tool-Bash' }));
        await complete();
        expect(bot.sendMessageParts).not.toHaveBeenCalled();
    });

    it('delivers the AttemptCompletion answer after progress narration', async () => {
        const { bot, complete } = fixture({ accumulatedText: 'Let me check.', earlySentText: 'Let me check.' });
        mocks.messages.mockReturnValue(
            stored({ type: 'text', text: 'Let me check.' }, { type: 'tool-Bash' }, { type: 'tool-AttemptCompletion', output: { result: 'Here it is.' } })
        );
        await complete();
        expect(bot.sendMessageParts).toHaveBeenCalledWith('c1', 'Here it is.', undefined);
    });

    it('quotes the question when another turn overlapped in the same DM', async () => {
        const { bot, complete } = fixture({ overlapped: true });
        mocks.messages.mockReturnValue(stored({ type: 'tool-Bash' }, { type: 'text', text: 'Answer two.' }));
        await complete();
        expect(bot.sendMessageParts).toHaveBeenCalledWith('c1', 'Answer two.', 'q1');
    });
});
