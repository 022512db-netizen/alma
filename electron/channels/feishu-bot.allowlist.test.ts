import { describe, expect, it, vi } from 'vitest';
import { FeishuBot, feishuAllowlistAllows, feishuAnswersUnaddressed, type FeishuSettings } from './feishu-bot';

// The allowlist (Discord: closedai777): with allowlistOnly on, only a direct
// message from a listed user and a group message in a listed group reach Alma.

describe('feishuAllowlistAllows', () => {
    const on: Partial<FeishuSettings> = { allowlistOnly: true, allowedUserIds: ['ou_a'], allowedChatIds: ['oc_g'] };

    it('lets everyone through while it is off', () => {
        expect(feishuAllowlistAllows(undefined, false, 'oc_dm', 'ou_x')).toBe(true);
        expect(feishuAllowlistAllows({ allowlistOnly: false }, true, 'oc_x', 'ou_x')).toBe(true);
    });

    it('gates a DM by its user and a group by its chat', () => {
        expect(feishuAllowlistAllows(on, false, 'oc_dm', 'ou_a')).toBe(true);
        expect(feishuAllowlistAllows(on, false, 'oc_dm', 'ou_x')).toBe(false);
        expect(feishuAllowlistAllows(on, false, 'oc_g', 'ou_x')).toBe(false);
        expect(feishuAllowlistAllows(on, true, 'oc_g', 'ou_x')).toBe(true);
        expect(feishuAllowlistAllows(on, true, 'oc_x', 'ou_a')).toBe(false);
    });

    it('turns everyone away when on with empty lists', () => {
        expect(feishuAllowlistAllows({ allowlistOnly: true }, false, 'oc_dm', 'ou_a')).toBe(false);
    });
});

describe('FeishuBot under the allowlist', () => {
    const settings: Partial<FeishuSettings> = { allowlistOnly: true, allowedUserIds: ['ou_a'], allowedChatIds: ['oc_g', 'oc_free'], noMentionChatIds: ['oc_free', 'oc_out'] };
    function bot() {
        const onMessage = vi.fn();
        const addToGroupHistory = vi.fn();
        const b = Object.create(FeishuBot.prototype) as FeishuBot;
        Object.assign(b, {
            onMessage,
            onCommand: vi.fn(),
            log: vi.fn(),
            logTag: '[FeishuBot]',
            botOpenId: 'ou_bot',
            groupHistory: new Map(),
            skippedMessages: new Map(),
            processedEvents: new Set(),
            blocked: [],
            addToGroupHistory,
            allows: (isGroup: boolean, chatId: string, userId: string) => feishuAllowlistAllows(settings, isGroup, chatId, userId),
            unaddressed: (chatId: string) => feishuAnswersUnaddressed(settings, chatId),
        });
        return { b, onMessage, addToGroupHistory };
    }
    const ev = (id: string, chatType: string, chatId: string, userId: string, text: string, mentioned = true) => ({
        sender: { sender_type: 'user', sender_id: { open_id: userId } },
        message: {
            message_id: id,
            chat_id: chatId,
            chat_type: chatType,
            message_type: 'text',
            content: JSON.stringify({ text }),
            mentions: mentioned ? [{ key: '@_user_1', id: { open_id: 'ou_bot' }, name: 'Alma' }] : [],
        },
    });
    const handle = (b: FeishuBot, e: unknown) => (b as unknown as { handleMessageEvent(e: unknown): Promise<void> }).handleMessageEvent(e);
    const blocked = (b: FeishuBot) => (b.getStatus as () => { blocked: unknown[] }).call({ ...b, consumerProcess: null }).blocked;

    it('answers the listed, turns the rest away unread, and shows who was turned away', async () => {
        const { b, onMessage, addToGroupHistory } = bot();
        await handle(b, ev('om_1', 'p2p', 'oc_dm', 'ou_a', 'hello'));
        await handle(b, ev('om_2', 'group', 'oc_g', 'ou_x', '@_user_1 hi'));
        expect(onMessage).toHaveBeenCalledTimes(2);

        onMessage.mockClear();
        addToGroupHistory.mockClear();
        await handle(b, ev('om_3', 'p2p', 'oc_dm2', 'ou_x', 'hello'));
        await handle(b, ev('om_4', 'group', 'oc_x', 'ou_a', '@_user_1 hi all'));
        await handle(b, ev('om_5', 'p2p', 'oc_dm2', 'ou_x', 'again'));
        expect(onMessage).not.toHaveBeenCalled();
        expect(addToGroupHistory).not.toHaveBeenCalled();
        expect(blocked(b)).toMatchObject([
            { kind: 'user', id: 'ou_x', preview: 'again' },
            { kind: 'group', id: 'oc_x', preview: 'hi all' },
        ]);
    });

    // Discord: immaculate_moose_46947 — a listed group answers without an @;
    // the others still need one, and the allowlist still turns groups away.
    it('answers every message in a group that needs no @, and only there', async () => {
        const { b, onMessage } = bot();
        await handle(b, ev('om_6', 'group', 'oc_free', 'ou_x', 'what time is it', false));
        expect(onMessage).toHaveBeenCalledTimes(1);
        onMessage.mockClear();
        await handle(b, ev('om_7', 'group', 'oc_g', 'ou_x', 'what time is it', false));
        await handle(b, ev('om_8', 'group', 'oc_out', 'ou_x', 'what time is it', false));
        expect(onMessage).not.toHaveBeenCalled();
    });
});
