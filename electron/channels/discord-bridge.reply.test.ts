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
    return { bridge, bot, complete };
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

    it('sends nothing for NO_REPLY, at the end or before a tool call', async () => {
        const { bot, complete } = fixture();
        mocks.messages.mockReturnValue(stored({ type: 'text', text: 'NO_REPLY' }));
        await complete();
        expect(bot.sendMessageParts).not.toHaveBeenCalled();

        const next = fixture();
        mocks.messages.mockReturnValue(stored({ type: 'text', text: 'NO_REPLY is the word it uses.' }));
        await next.complete();
        expect(next.bot.sendMessageParts).toHaveBeenCalledTimes(1);
    });

    it('quotes the question when another turn overlapped in the same DM', async () => {
        const { bot, complete } = fixture({ overlapped: true });
        mocks.messages.mockReturnValue(stored({ type: 'tool-Bash' }, { type: 'text', text: 'Answer two.' }));
        await complete();
        expect(bot.sendMessageParts).toHaveBeenCalledWith('c1', 'Answer two.', 'q1');
    });
});

describe('Discord reply assembly', () => {
    it('keeps the first chunk the first row carries', async () => {
        const { bridge, bot, complete } = fixture({ hadToolCalls: false });
        const ws = (type: string, data: Record<string, unknown>) => (bridge as any).handleWsMessage({ type, data });
        ws('message_added', { id: 'a1', threadId: 't1', message: { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: 'Short ', state: 'streaming' }] } });
        ws('message_delta', { threadId: 't1', messageId: 'a1', deltas: [{ type: 'text_append', partType: 'text', text: 'answer from the mock.' }] });
        const gen = (bridge as any).activeGenerations.get('t1');
        expect(gen.accumulatedText).toBe('Short answer from the mock.');
        // No stored row to read: the reply is the assembled text.
        await complete();
        expect(bot.sendMessageParts).toHaveBeenCalledWith('c1', 'Short answer from the mock.', undefined);
    });

    it('acknowledges a tool call with the whole text, and the reply does not repeat it', async () => {
        const { bridge, bot, complete } = fixture({ hadToolCalls: false });
        const sent = vi.fn(async () => 'm0');
        (bridge as any).sendMessageDedup = sent;
        const ws = (type: string, data: Record<string, unknown>) => (bridge as any).handleWsMessage({ type, data });
        ws('message_added', { id: 'a1', threadId: 't1', message: { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: 'Let ', state: 'streaming' }] } });
        ws('message_delta', {
            threadId: 't1',
            messageId: 'a1',
            deltas: [
                { type: 'text_append', partType: 'text', text: 'me check.' },
                { type: 'part_add', part: { type: 'tool-Bash' } },
            ],
        });
        expect(sent).toHaveBeenCalledWith('c1', 'Let me check.', undefined);
        mocks.messages.mockReturnValue(stored({ type: 'text', text: 'Let me check.' }, { type: 'tool-Bash' }, { type: 'text', text: 'Found it.' }));
        await complete();
        expect(bot.sendMessageParts).toHaveBeenCalledTimes(1);
        expect(bot.sendMessageParts).toHaveBeenCalledWith('c1', 'Found it.', undefined);
    });

    it('delivers the main assistant reply instead of a newer subagent row and ignores nested parts', async () => {
        const { bridge, bot } = fixture({ hadToolCalls: true });
        mocks.messages.mockReturnValue([
            { id: 'u1', message: { role: 'user', parts: [{ type: 'text', text: 'hi' }] } },
            {
                id: 'a1',
                message: {
                    role: 'assistant',
                    parts: [
                        { type: 'tool-Task', toolCallId: 'tc_1' },
                        { type: 'text', text: 'Subagent nested text', parentToolCallId: 'tc_1' },
                        { type: 'text', text: 'Main final answer.' },
                    ],
                },
            },
            {
                id: 'sub1',
                parentToolCallId: 'tc_1',
                message: { role: 'assistant', parts: [{ type: 'text', text: 'Subagent row answer' }] },
            },
        ]);
        await (bridge as any).handleGenerationCompleted({ threadId: 't1', assistantMessageId: 'a1' });
        expect(bot.sendMessageParts).toHaveBeenCalledTimes(1);
        expect(bot.sendMessageParts).toHaveBeenCalledWith('c1', 'Main final answer.', undefined);
    });

    it('refreshes lastActivity when subagent_message_delta arrives for an active turn', () => {
        const { bridge } = fixture();
        const gen = (bridge as any).activeGenerations.get('t1');
        gen.generationTimer = {} as any;
        gen.lastActivity = 1000;
        (bridge as any).handleWsMessage({
            type: 'subagent_message_delta',
            data: { context: { threadId: 't1', parentToolCallId: 'tc_1' }, deltas: [] },
        });
        expect(gen.lastActivity).toBeGreaterThan(1000);
    });
});
