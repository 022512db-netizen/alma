/* eslint-disable @typescript-eslint/no-explicit-any */
import { describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({ post: vi.fn() }));
vi.mock('./discord-bot', () => ({ DiscordBot: class {} }));
vi.mock('../database-sqlite', () => ({ databaseService: { getSettings: () => null } }));
vi.mock('./channel-mapping', () => ({ channelMappingService: {}, getWorkspaceIdForChannel: vi.fn() }));
vi.mock('./model-picker-providers', () => ({ listModelPickerProviders: vi.fn(), getModelPickerProvider: vi.fn() }));
vi.mock('./tts-utils', () => ({ shouldSendVoiceReply: vi.fn(), shouldSendVoiceSmart: vi.fn(), textToSpeech: vi.fn() }));
vi.mock('./discord-wire', () => ({
    goDiscordBrainEnabled: () => true,
    postGoDiscordBrain: mocks.post,
    registerGoDiscordBrain: () => 'b1',
    unregisterGoDiscordBrain: vi.fn(),
    goDiscordRestOf: () => null,
}));
import { DiscordBridge } from './discord-bridge';

function goBridge() {
    const bridge = new DiscordBridge({ enabled: false, botToken: '' }, 1);
    const bot = { sendMessageParts: vi.fn(async () => ['m1']) };
    Object.assign(bridge as any, { bot, goBrainId: 'b1', goSend: true });
    return { bridge, bot };
}

// go-bridge(dc send): with the dedup in Go, Node's own sends claim from Go's
// table, and a send the brain already claimed skips the dedup here.
describe('DiscordBridge with the send dedup in Go', () => {
    it("claims a send from Go and honors Go's suppression", async () => {
        const { bridge, bot } = goBridge();
        mocks.post.mockResolvedValueOnce({ claim: 123 }).mockResolvedValueOnce({ claim: null });
        expect(await bridge.sendMessageParts('c1', 'hi', 'r1')).toEqual(['m1']);
        expect(await bridge.sendMessageParts('c1', 'hi', 'r1')).toBeNull();
        expect(mocks.post.mock.calls.map(c => c[0])).toEqual([
            { op: 'claim', id: 'b1', channelId: 'c1', text: 'hi', replyTo: 'r1' },
            { op: 'claim', id: 'b1', channelId: 'c1', text: 'hi', replyTo: 'r1' },
        ]);
        expect(bot.sendMessageParts).toHaveBeenCalledTimes(1);
        expect((bridge as any).recentlySentMessages.size).toBe(0);
        expect(bridge.goSendDedup()).toBe(true);
    });

    it("falls back to this side's table when Go does not answer", async () => {
        const { bridge, bot } = goBridge();
        mocks.post.mockRejectedValue(new Error('down'));
        expect(await bridge.sendMessageParts('c2', 'x')).toEqual(['m1']);
        expect(await bridge.sendMessageParts('c2', 'x')).toBeNull();
        expect(bot.sendMessageParts).toHaveBeenCalledTimes(1);
        mocks.post.mockReset();
    });

    it("sends the brain's claimed send without a second claim", async () => {
        const { bridge, bot } = goBridge();
        mocks.post.mockReset();
        expect(await bridge.goBridgeCall('send', { channelId: 'c3', text: 't', replyTo: null, claimed: true })).toEqual(['m1']);
        expect(await bridge.goBridgeCall('send', { channelId: 'c3', text: 't', replyTo: null, claimed: true })).toEqual(['m1']);
        expect(mocks.post).not.toHaveBeenCalled();
        expect(bot.sendMessageParts).toHaveBeenCalledTimes(2);
    });
});
