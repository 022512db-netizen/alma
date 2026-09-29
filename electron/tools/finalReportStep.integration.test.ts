import { describe, expect, it } from 'vitest';
import { stepCountIs, streamText, tool, zodSchema } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { z } from 'zod';

import { finalReportStep } from './emptySubagentResult';

const usage = {
    inputTokens: { total: 10, noCache: 10, cacheRead: undefined, cacheWrite: undefined },
    outputTokens: { total: 5, text: 5, reasoning: undefined },
};

describe('subagent final report step (real streamText)', () => {
    it('a model that would keep calling tools still ends with a report at the step limit', async () => {
        const toolChoices: unknown[] = [];
        let lastPrompt = '';
        // Calls a tool on every step it is allowed to — the long-task pattern
        // that used to hit stopWhen with no text at all.
        const model = new MockLanguageModelV3({
            doStream: async options => {
                toolChoices.push(options.toolChoice?.type);
                lastPrompt = JSON.stringify(options.prompt);
                const mayCallTools = options.toolChoice?.type !== 'none';
                return {
                    stream: new ReadableStream({
                        start(controller) {
                            controller.enqueue({ type: 'stream-start', warnings: [] });
                            if (mayCallTools) {
                                controller.enqueue({ type: 'tool-call', toolCallId: `c${toolChoices.length}`, toolName: 'Grep', input: '{"q":"x"}' });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'tool-calls', raw: 'tool-calls' }, usage });
                            } else {
                                controller.enqueue({ type: 'text-start', id: 't' });
                                controller.enqueue({ type: 'text-delta', id: 't', delta: 'Report: searched three times.' });
                                controller.enqueue({ type: 'text-end', id: 't' });
                                controller.enqueue({ type: 'finish', finishReason: { unified: 'stop', raw: 'stop' }, usage });
                            }
                            controller.close();
                        },
                    }),
                };
            },
        });
        const maxSteps = 4;
        const result = streamText({
            model,
            prompt: 'Investigate.',
            tools: { Grep: tool({ inputSchema: zodSchema(z.object({ q: z.string() })), execute: async () => 'hit' }) },
            stopWhen: stepCountIs(maxSteps),
            prepareStep: async ({ stepNumber, messages }) => finalReportStep(stepNumber, maxSteps, messages) ?? {},
        });
        await result.consumeStream();

        expect(toolChoices).toEqual(['auto', 'auto', 'auto', 'none']);
        expect(await result.text).toBe('Report: searched three times.');
        // The tools are still sent (providers reject tool history without them)
        // and the model is told why it may not use them.
        expect(lastPrompt).toContain('step limit');
    });
});
