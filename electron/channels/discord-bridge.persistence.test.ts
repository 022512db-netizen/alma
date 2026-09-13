import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { DiscordBot } from './discord-bot';

const mocks = vi.hoisted(() => ({ sendDM: vi.fn(), addMessage: vi.fn(), mapping: vi.fn(), fetchUser: vi.fn() }));
vi.mock('./discord-bot', () => ({ DiscordBot: class {} }));
vi.mock('../database-sqlite', () => ({ databaseService: { addMessage: mocks.addMessage } }));
vi.mock('./channel-mapping', () => ({ channelMappingService: { getActiveMapping: mocks.mapping }, getWorkspaceIdForChannel: vi.fn() }));
vi.mock('./model-picker-providers', () => ({ listModelPickerProviders: vi.fn(), getModelPickerProvider: vi.fn() }));
vi.mock('./tts-utils', () => ({ shouldSendVoiceReply: vi.fn(), shouldSendVoiceSmart: vi.fn(), textToSpeech: vi.fn() }));
import { DiscordBridge } from './discord-bridge';

beforeEach(() => vi.resetAllMocks());
const bridge = () => {
    const instance = new DiscordBridge({ enabled: false, botToken: '' }, 1);
    instance['bot'] = {
        sendDM: mocks.sendDM,
        getClient: () => ({ users: { fetch: mocks.fetchUser } }),
    } as unknown as DiscordBot;
    return instance;
};
describe('Discord outgoing message persistence', () => {
    it('stores the sent text in canonical parts so original-history readers can see it', async () => {
        mocks.sendDM.mockResolvedValue('discord-message');
        mocks.fetchUser.mockResolvedValue({ createDM: async () => ({ id: 'discord-dm' }) });
        mocks.mapping.mockReturnValue({ threadId: 'alma-thread' });
        const text = '第一行\n原始回复 "quoted" — 截止 2026-09-14';
        expect(await bridge().sendDM('fixture-user', text)).toBe('discord-message');
        expect(mocks.mapping).toHaveBeenCalledWith('discord', 'discord-dm', 'fixture-user');
        expect(mocks.addMessage).toHaveBeenCalledWith(
            'alma-thread',
            {
                id: expect.any(String),
                role: 'assistant',
                parts: [{ type: 'text', text }],
            },
            { appendToActivePath: true }
        );
        expect(mocks.addMessage.mock.calls[0][1]).not.toHaveProperty('content');
    });
    it('does not invent a stored reply when delivery failed', async () => {
        mocks.sendDM.mockResolvedValue(null);
        expect(await bridge().sendDM('fixture-user', 'not sent')).toBeNull();
        expect(mocks.addMessage).not.toHaveBeenCalled();
        expect(mocks.fetchUser).not.toHaveBeenCalled();
    });
});
