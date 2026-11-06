import type { ModelMessage } from 'ai';
import { describe, expect, it } from 'vitest';
import { acpReplayBudgetTokens, boundAcpReplayMessages } from './acp-replay-budget';
import { estimateTokensFromText } from './token-counter';

const user = (text: string): ModelMessage => ({ role: 'user', content: [{ type: 'text', text }] });
const assistantCall = (id: string, input: unknown): ModelMessage => ({
    role: 'assistant',
    content: [{ type: 'tool-call', toolCallId: id, toolName: 'Read', input }],
});
const toolResult = (id: string, value: string): ModelMessage => ({
    role: 'tool',
    content: [{ type: 'tool-result', toolCallId: id, toolName: 'Read', output: { type: 'text', value } }],
});

const tokens = (messages: ModelMessage[]) => messages.reduce((sum, m) => sum + estimateTokensFromText(JSON.stringify(m.content)) + 4, 0);

/** A long agent thread: many turns, each with a big tool result (ferock's case). */
function longThread(turns: number, resultChars: number): ModelMessage[] {
    const messages: ModelMessage[] = [{ role: 'system', content: 'You are Alma.' }];
    for (let t = 0; t < turns; t++) {
        messages.push(user(`step ${t}`), assistantCall(`c${t}`, { file_path: `/f${t}` }), toolResult(`c${t}`, 'x'.repeat(resultChars)));
        messages.push({ role: 'assistant', content: [{ type: 'text', text: `done ${t}` }] });
    }
    messages.push(user('and now the next thing'));
    return messages;
}

describe('boundAcpReplayMessages', () => {
    it('returns the same array when the history already fits', () => {
        const messages = longThread(3, 100);
        const result = boundAcpReplayMessages(messages, { maxTokens: 100_000 });
        expect(result.messages).toBe(messages);
        expect(result.omittedMessages).toBe(0);
    });

    it('keeps a fresh-session replay of a thread far over the window within budget', () => {
        // ~60 turns × 200k chars of tool output ≈ 3M tokens: one flattened prompt of
        // this size is what made Claude Code fail with "too_few_groups" / "Prompt is too long".
        const messages = longThread(60, 200_000);
        const maxTokens = acpReplayBudgetTokens(200_000);
        expect(tokens(messages)).toBeGreaterThan(maxTokens * 10);

        const result = boundAcpReplayMessages(messages, { maxTokens });
        expect(tokens(result.messages)).toBeLessThanOrEqual(maxTokens);
        expect(result.clippedParts).toBeGreaterThan(0);
        // The system prompt and the latest user message survive untouched.
        expect(result.messages[0]).toBe(messages[0]);
        expect(result.messages.at(-1)).toBe(messages.at(-1));
    });

    it('leaves out the oldest turns at a user boundary when clipping is not enough', () => {
        const messages = longThread(400, 50_000);
        const result = boundAcpReplayMessages(messages, { maxTokens: 20_000 });
        expect(result.omittedMessages).toBeGreaterThan(0);
        expect(tokens(result.messages)).toBeLessThanOrEqual(20_000);
        expect(result.messages[0].role).toBe('system');
        expect(result.messages[1]).toMatchObject({ role: 'user', content: expect.stringContaining(`${result.omittedMessages} earliest messages`) });
        // The kept history starts with a user message, so every tool call keeps its result.
        expect(result.messages[2].role).toBe('user');
        const calls = new Set<string>();
        for (const m of result.messages) {
            if (!Array.isArray(m.content)) continue;
            for (const part of m.content as Array<{ type: string; toolCallId?: string }>) {
                if (part.type === 'tool-call') calls.add(part.toolCallId!);
                if (part.type === 'tool-result') expect(calls.has(part.toolCallId!)).toBe(true);
            }
        }
        expect(result.messages.at(-1)).toBe(messages.at(-1));
    });

    it('never clips the latest user message, which a live session sends on its own', () => {
        const huge = 'y'.repeat(100_000);
        const messages = [user('old'), toolResult('c0', 'z'.repeat(100_000)), user(huge)];
        const result = boundAcpReplayMessages(messages, { maxTokens: 1_000 });
        const last = result.messages.at(-1)!;
        expect(last).toBe(messages[2]);
        expect(result.messages.filter(m => m.role === 'user').at(-1)).toBe(messages[2]);
    });

    it('replaces older attachments with a note once over budget', () => {
        const messages: ModelMessage[] = [
            { role: 'user', content: [{ type: 'file', mediaType: 'image/png', data: 'A'.repeat(400_000) }] },
            { role: 'assistant', content: [{ type: 'text', text: 'nice picture' }] },
            user('what next'),
        ];
        const result = boundAcpReplayMessages(messages, { maxTokens: 10_000 });
        expect(result.messages[0].content).toEqual([{ type: 'text', text: '[image/png attachment left out of this replay]' }]);
    });
});
