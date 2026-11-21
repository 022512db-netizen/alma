import { describe, expect, it } from 'vitest';
import { convertToModelMessages, generateText, type UIMessage } from 'ai';
import { createAnthropic } from '@ai-sdk/anthropic';
import {
    noticesForModel,
    parseThreadNotice,
    THREAD_NOTICE_MAX_LENGTH,
    THREAD_NOTICE_MODEL_PREFIX,
    ThreadNoticeError,
    threadNoticeMessage,
    threadNoticeNoContext,
} from './threadNotice';

describe('parseThreadNotice', () => {
    it('returns the trimmed text', () => {
        expect(parseThreadNotice({ text: '  SSH 隧道断线，正在重连\n' })).toBe('SSH 隧道断线，正在重连');
    });

    it('rejects a missing, blank or oversized text with a 400', () => {
        for (const body of [undefined, null, 'text', {}, { text: '   ' }, { text: 42 }, { text: 'x'.repeat(THREAD_NOTICE_MAX_LENGTH + 1) }]) {
            let error: unknown;
            try {
                parseThreadNotice(body);
            } catch (e) {
                error = e;
            }
            expect(error).toBeInstanceOf(ThreadNoticeError);
            expect((error as ThreadNoticeError).status).toBe(400);
        }
    });
});

/** The Anthropic request body `generateText` sends for this UI history, as a turn builds it. */
async function anthropicBody(history: UIMessage[]): Promise<{ messages: unknown[] }> {
    let body: { messages: unknown[] } | undefined;
    const anthropic = createAnthropic({
        apiKey: 'test',
        fetch: async (_url, init) => {
            body = JSON.parse(String(init?.body));
            return new Response(
                JSON.stringify({
                    id: 'msg_1',
                    type: 'message',
                    role: 'assistant',
                    model: 'claude-test',
                    content: [{ type: 'text', text: 'ok' }],
                    stop_reason: 'end_turn',
                    usage: { input_tokens: 1, output_tokens: 1 },
                }),
                { status: 200, headers: { 'content-type': 'application/json' } }
            );
        },
    });
    await generateText({ model: anthropic('claude-test'), messages: await convertToModelMessages(noticesForModel(history)) });
    return body!;
}

describe('thread notices in the model context', () => {
    const user1: UIMessage = { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'deploy the tunnel' }] };
    const reply: UIMessage = { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: 'Tunnel is up; I will watch it.' }] };
    const user2: UIMessage = { id: 'u2', role: 'user', parts: [{ type: 'text', text: 'status?' }] };

    it('stores the notice as a marked assistant row', () => {
        expect(threadNoticeMessage('n1', 'tunnel dropped', false)).toEqual({
            id: 'n1',
            role: 'assistant',
            parts: [{ type: 'text', text: 'tunnel dropped' }],
            metadata: { threadNotice: true },
        });
        expect(threadNoticeMessage('n1', 'x', true).metadata).toEqual({ threadNotice: true, noContext: true });
        expect(threadNoticeNoContext({ text: 'x', noContext: true })).toBe(true);
        expect(threadNoticeNoContext({ text: 'x', noContext: 'yes' })).toBe(false);
    });

    it('leaves every message before a notice byte-identical in the request (pseudoyu: prompt cache)', async () => {
        // The history the previous turn sent, through the reply.
        const before = await anthropicBody([user1, reply, user2]);
        const notice = threadNoticeMessage('n1', 'SSH tunnel dropped, reconnecting', false);
        const after = await anthropicBody([user1, reply, notice, user2]);

        expect(JSON.stringify(after.messages.slice(0, 2))).toBe(JSON.stringify(before.messages.slice(0, 2)));
        // The notice reaches the model in the user turn after the reply, not inside the reply.
        expect((after.messages[2] as { role: string }).role).toBe('user');
        const tail = JSON.stringify(after.messages.slice(2));
        expect(tail).toContain('SSH tunnel dropped, reconnecting');
        expect(tail).toContain('not typed by the user');
    });

    it('an unmarked assistant notice (the old row) is merged into the reply — what broke the cache', async () => {
        const before = await anthropicBody([user1, reply, user2]);
        const legacy: UIMessage = { id: 'n0', role: 'assistant', parts: [{ type: 'text', text: 'SSH tunnel dropped' }] };
        const after = await anthropicBody([user1, reply, legacy, user2]);
        expect(JSON.stringify(after.messages[1])).not.toBe(JSON.stringify(before.messages[1]));
    });

    it('drops a --no-context notice and passes histories without notices through as they are', () => {
        const hidden = threadNoticeMessage('n2', 'heartbeat', true);
        expect(noticesForModel([user1, reply, hidden, user2])).toEqual([user1, reply, user2]);
        const plain = [user1, reply, user2];
        expect(noticesForModel(plain)).toBe(plain);
        const shown = noticesForModel([user1, reply, threadNoticeMessage('n3', 'done', false)]);
        expect(shown[2]).toEqual({ id: 'n3', role: 'user', parts: [{ type: 'text', text: `${THREAD_NOTICE_MODEL_PREFIX}\n\ndone` }] });
    });
});
