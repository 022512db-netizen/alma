import { describe, expect, it } from 'vitest';
import { streamText, stepCountIs, tool, zodSchema, type ModelMessage } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { z } from 'zod';
import { CompletionRecovery } from './completionRecovery';

describe('AI SDK tool-loop completion recovery', () => {
    it('recovers after four actual tool steps and three reminders without requiring another user message', async () => {
        const recovery = new CompletionRecovery();
        let calls = 0;
        let toolExecutions = 0;
        let reminders = 0;
        const model = new MockLanguageModelV3({
            doStream: async () => {
                const call = ++calls;
                return {
                    stream: new ReadableStream({
                        start(controller) {
                            controller.enqueue({ type: 'stream-start', warnings: [] });
                            if (call <= 4) {
                                if (call === 1) {
                                    controller.enqueue({ type: 'text-start', id: 'preamble' });
                                    controller.enqueue({ type: 'text-delta', id: 'preamble', delta: 'Let me check that session.' });
                                    controller.enqueue({ type: 'text-end', id: 'preamble' });
                                }
                                controller.enqueue({ type: 'tool-call', toolCallId: `check-${call}`, toolName: 'Check', input: '{}' });
                            } else {
                                controller.enqueue({ type: 'text-start', id: 'answer' });
                                controller.enqueue({ type: 'text-delta', id: 'answer', delta: 'Checked all four records. Here is the result.' });
                                controller.enqueue({ type: 'text-end', id: 'answer' });
                            }
                            controller.enqueue({
                                type: 'finish',
                                finishReason: { unified: call <= 4 ? 'tool-calls' : 'stop', raw: call <= 4 ? 'tool_calls' : 'stop' },
                                usage: {
                                    inputTokens: { total: 100, noCache: 100, cacheRead: undefined, cacheWrite: undefined },
                                    outputTokens: { total: 10, text: 10, reasoning: undefined },
                                },
                            });
                            controller.close();
                        },
                    }),
                };
            },
        });
        const tools = {
            Check: tool({
                inputSchema: zodSchema(z.object({})),
                execute: async () => {
                    toolExecutions++;
                    return 'checked';
                },
            }),
        };
        let messages: ModelMessage[] = [{ role: 'user', content: 'Inspect four records and report the result.' }];
        let answer = '';
        for (;;) {
            const result = streamText({
                model,
                messages,
                tools,
                stopWhen: stepCountIs(4),
                prepareStep: ({ stepNumber }) => {
                    if (stepNumber > 0 && recovery.takeStepReminder()) reminders++;
                    return {};
                },
            });
            answer += await result.text;
            const steps = await result.steps;
            const last = steps.at(-1)!;
            const retry = recovery.shouldRetry({
                aborted: false,
                finishReason: last.finishReason,
                calledOtherTools: steps.some(step => step.toolCalls.length > 0),
                calledCompletion: false,
                hasFinalAnswer: last.finishReason === 'stop' && !last.toolCalls.length && !!last.text.trim(),
            });
            if (!retry) break;
            recovery.startRetry();
            messages = [...messages, ...(await result.response).messages, { role: 'user', content: 'Continue and present the final result.' }];
        }
        expect(reminders).toBe(3);
        expect(toolExecutions).toBe(4);
        expect(calls).toBe(5);
        expect(recovery.retryCount).toBe(1);
        expect(answer).toContain('Here is the result.');
        expect(messages.filter(message => message.role === 'user')).toHaveLength(2); // original + automatic nudge, not user intervention
    });
});
