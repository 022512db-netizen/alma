import { beforeEach, describe, expect, it, vi } from 'vitest';
import { generateText } from 'ai';
import type { ModelMessage } from 'ai';

import { compactModelMessages } from './context-compactor';

vi.mock('ai', async importOriginal => {
    const actual = await importOriginal<typeof import('ai')>();
    return {
        ...actual,
        generateText: vi.fn(),
    };
});

const generateTextMock = vi.mocked(generateText);

const asModelMessage = (message: unknown): ModelMessage => message as ModelMessage;

describe('compactModelMessages', () => {
    beforeEach(() => {
        generateTextMock.mockReset();
        generateTextMock.mockResolvedValue({
            text: '## Conversation Summary\n\n### Objective\nContinue the active task.',
        } as Awaited<ReturnType<typeof generateText>>);
    });

    it('keeps tool call/result continuity and injects continuation reminder for in-progress tasks', async () => {
        const messages: ModelMessage[] = [
            asModelMessage({
                role: 'user',
                content: 'Please reply to unresolved review comments and resolve them.',
            }),
            asModelMessage({
                role: 'assistant',
                content: [{ type: 'tool-call', toolName: 'Grep', toolCallId: 'call-1', input: { pattern: 'review' } }],
            }),
            asModelMessage({
                role: 'tool',
                content: [{ type: 'tool-result', toolCallId: 'call-1', result: 'found unresolved comments' }],
            }),
            asModelMessage({
                role: 'assistant',
                content: [{ type: 'tool-call', toolName: 'Bash', toolCallId: 'call-2', input: { command: 'gh pr review' } }],
            }),
            asModelMessage({
                role: 'tool',
                content: [{ type: 'tool-result', toolCallId: 'call-2', result: 'review command executed' }],
            }),
        ];

        const result = await compactModelMessages(messages, '', {
            targetTokenLimit: 10_000,
            keepRecentMessages: 1,
            model: {} as never,
        });

        expect(result).not.toBeNull();
        expect(result?.compactedCount).toBe(3);

        const compacted = result!.messages;
        expect(compacted[0].role).toBe('user');
        expect(String(compacted[0].content)).toContain('<context_summary>');
        expect(compacted[1].role).toBe('user');
        expect(String(compacted[1].content)).toContain('Continue the same in-progress task');
        expect(String(compacted[1].content)).toContain('Please reply to unresolved review comments');

        // The kept segment should not start with an orphaned tool result.
        expect(compacted[2].role).toBe('assistant');
        expect(compacted[3].role).toBe('tool');
    });

    it('sanitizes structured tool results in kept messages after compaction', async () => {
        const messages: ModelMessage[] = [
            asModelMessage({ role: 'user', content: 'Please continue the task.' }),
            asModelMessage({ role: 'assistant', content: 'Sure, checking recent results.' }),
            asModelMessage({ role: 'user', content: 'Keep the latest tool output intact.' }),
            asModelMessage({
                role: 'assistant',
                content: [{ type: 'tool-call', toolName: 'Read', toolCallId: 'call-3', input: { file_path: 'foo.json' } }],
            }),
            asModelMessage({
                role: 'tool',
                content: [{ type: 'tool-result', toolCallId: 'call-3', result: { nested: { ok: true }, items: [1, 2, 3] } }],
            }),
        ];

        const result = await compactModelMessages(messages, '', {
            targetTokenLimit: 10_000,
            keepRecentMessages: 1,
            model: {} as never,
        });

        expect(result).not.toBeNull();
        const compacted = result!.messages;
        expect(compacted[2].role).toBe('assistant');
        expect(compacted[3].role).toBe('tool');
        expect(Array.isArray(compacted[3].content)).toBe(true);
        const toolResultPart = (compacted[3].content as Array<{ type: string; result?: unknown }>)[0];
        expect(toolResultPart.type).toBe('tool-result');
        expect(typeof toolResultPart.result).toBe('string');
        expect(toolResultPart.result).toContain('nested');
    });

    it('returns null without calling summarization when there are too few messages', async () => {
        const messages: ModelMessage[] = [
            asModelMessage({ role: 'user', content: 'hello' }),
            asModelMessage({ role: 'assistant', content: 'hi' }),
            asModelMessage({ role: 'user', content: 'can you help?' }),
            asModelMessage({ role: 'assistant', content: 'sure' }),
        ];

        const result = await compactModelMessages(messages, '', {
            targetTokenLimit: 10_000,
            keepRecentMessages: 1,
            model: {} as never,
        });

        expect(result).toBeNull();
        expect(generateTextMock).not.toHaveBeenCalled();
    });
});
