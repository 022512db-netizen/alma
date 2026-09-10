import { describe, expect, it, vi } from 'vitest';
import { generateText, stepCountIs, streamText, tool, zodSchema } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { z } from 'zod';

import { compactModelMessages, estimateModelMessagesTokens } from './context-compactor';

vi.mock('ai', async importOriginal => {
    const actual = await importOriginal<typeof import('ai')>();
    return { ...actual, generateText: vi.fn() };
});

describe('mid-turn auto-compaction integration', () => {
    it('compacts a huge tool image before streamText makes the next provider request', async () => {
        vi.mocked(generateText).mockResolvedValue({ text: 'The deck is built; continue visual QA.' } as Awaited<ReturnType<typeof generateText>>);
        const hugeBase64 = 'A'.repeat(1_253_200);
        const providerPrompts: unknown[] = [];
        let call = 0;
        const model = new MockLanguageModelV3({
            doStream: async options => {
                providerPrompts.push(options.prompt);
                call++;
                return {
                    stream: new ReadableStream({
                        start(controller) {
                            controller.enqueue({ type: 'stream-start', warnings: [] });
                            if (call === 1) {
                                controller.enqueue({
                                    type: 'tool-call',
                                    toolCallId: 'read-sheet',
                                    toolName: 'Read',
                                    input: JSON.stringify({ file_path: 'sheet1.png' }),
                                });
                                controller.enqueue({
                                    type: 'finish',
                                    finishReason: { unified: 'tool-calls', raw: 'tool-calls' },
                                    usage: {
                                        inputTokens: { total: 230_000, noCache: 230_000, cacheRead: undefined, cacheWrite: undefined },
                                        outputTokens: { total: 100, text: 100, reasoning: undefined },
                                    },
                                });
                            } else {
                                controller.enqueue({ type: 'text-start', id: 'answer' });
                                controller.enqueue({ type: 'text-delta', id: 'answer', delta: 'done' });
                                controller.enqueue({ type: 'text-end', id: 'answer' });
                                controller.enqueue({
                                    type: 'finish',
                                    finishReason: { unified: 'stop', raw: 'stop' },
                                    usage: {
                                        inputTokens: { total: 500, noCache: 500, cacheRead: undefined, cacheWrite: undefined },
                                        outputTokens: { total: 1, text: 1, reasoning: undefined },
                                    },
                                });
                            }
                            controller.close();
                        },
                    }),
                };
            },
        });

        const read = tool({
            description: 'Return a rendered slide sheet.',
            inputSchema: zodSchema(z.object({ file_path: z.string() })),
            execute: async () => ({ content: 'Rendered slide sheet.', image_base64: hugeBase64, mime_type: 'image/png' }),
            toModelOutput: ({ output }) => ({
                type: 'content' as const,
                value: [
                    { type: 'text' as const, text: output.content },
                    { type: 'file' as const, data: { type: 'data' as const, data: output.image_base64 }, mediaType: output.mime_type },
                ],
            }),
        });

        const result = streamText({
            model,
            prompt: 'Build and review the deck.',
            tools: { Read: read },
            stopWhen: stepCountIs(2),
            prepareStep: async ({ stepNumber, messages }) => {
                if (stepNumber === 0 || estimateModelMessagesTokens(messages, true) < 800_000) return {};
                const compacted = await compactModelMessages(messages, '', {
                    targetTokenLimit: Math.floor(1_048_576 * 0.6),
                    keepRecentMessages: 1,
                    wireSafeBinary: true,
                    model: {} as never,
                });
                return compacted ? { messages: compacted.messages } : {};
            },
        });
        await result.consumeStream();

        expect(providerPrompts).toHaveLength(2);
        expect(JSON.stringify(providerPrompts[0])).not.toContain(hugeBase64);
        expect(JSON.stringify(providerPrompts[1])).not.toContain(hugeBase64);
        expect(JSON.stringify(providerPrompts[1])).toContain('Inline image omitted by automatic context compaction');
    });
});
