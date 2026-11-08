import { describe, expect, it } from 'vitest';
import { streamText, stepCountIs, tool, zodSchema, type ModelMessage } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { z } from 'zod';
import { deferredToolsCalled, noteDeferredToolsLoaded } from './activeToolSet';

// A model calls Read, which this turn left out of activeTools: the next step has
// Read and says so, and the second call reads the file.
describe('a call to a catalog tool the turn left out', () => {
    it('loads it for the next step instead of leaving the model at "unavailable"', async () => {
        const seen: { tools: string[]; lastTool: string }[] = [];
        let call = 0;
        const model = new MockLanguageModelV3({
            doStream: async ({ tools, prompt }) => {
                const n = ++call;
                const last = [...prompt].reverse().find(m => m.role === 'tool');
                seen.push({ tools: (tools ?? []).map(t => t.name), lastTool: JSON.stringify(last?.content ?? '') });
                return {
                    stream: new ReadableStream({
                        start(controller) {
                            controller.enqueue({ type: 'stream-start', warnings: [] });
                            if (n <= 2) {
                                controller.enqueue({ type: 'tool-call', toolCallId: `read-${n}`, toolName: 'Read', input: '{"file_path":"/a.png"}' });
                            } else {
                                controller.enqueue({ type: 'text-start', id: 't' });
                                controller.enqueue({ type: 'text-delta', id: 't', delta: 'done' });
                                controller.enqueue({ type: 'text-end', id: 't' });
                            }
                            controller.enqueue({
                                type: 'finish',
                                finishReason: { unified: n <= 2 ? 'tool-calls' : 'stop', raw: n <= 2 ? 'tool_calls' : 'stop' },
                                usage: {
                                    inputTokens: { total: 1, noCache: 1, cacheRead: undefined, cacheWrite: undefined },
                                    outputTokens: { total: 1, text: 1, reasoning: undefined },
                                },
                            });
                            controller.close();
                        },
                    }),
                };
            },
        });
        let reads = 0;
        const tools = {
            Bash: tool({ inputSchema: zodSchema(z.object({ command: z.string() })), execute: async () => 'ok' }),
            ToolSearch: tool({ inputSchema: zodSchema(z.object({ query: z.string() })), execute: async () => ({ tools: [] }) }),
            Read: tool({
                inputSchema: zodSchema(z.object({ file_path: z.string() })),
                execute: async () => {
                    reads++;
                    return 'the image';
                },
            }),
        };
        const initial = ['Bash', 'ToolSearch'];
        const activated = new Set<string>();
        const result = streamText({
            model,
            messages: [{ role: 'user', content: 'what is in /a.png?' }] as ModelMessage[],
            tools,
            activeTools: initial as (keyof typeof tools)[],
            stopWhen: stepCountIs(5),
            prepareStep: ({ steps, messages }) => {
                const called = deferredToolsCalled(steps.at(-1)?.toolCalls as never, new Set(Object.keys(tools)), new Set([...initial, ...activated]));
                for (const name of called.values()) activated.add(name);
                const out: { messages?: ModelMessage[]; activeTools?: (keyof typeof tools)[] } = {};
                const noted = noteDeferredToolsLoaded(messages, called);
                if (noted !== messages) out.messages = noted;
                if (activated.size) out.activeTools = [...initial, ...activated] as (keyof typeof tools)[];
                return out;
            },
        });
        expect(await result.text).toBe('done');
        expect(seen[0].tools).not.toContain('Read');
        expect(seen[1].tools).toContain('Read');
        expect(seen[1].lastTool).toContain('it is loaded now');
        expect(reads).toBe(1);
    });

    it('leaves alone calls to tools that do not exist or are already active', () => {
        const catalog = new Set(['Read', 'Bash']);
        const calls = [
            { toolCallId: '1', toolName: 'Nope', invalid: true },
            { toolCallId: '2', toolName: 'Bash', invalid: true },
            { toolCallId: '3', toolName: 'Read' },
            { toolCallId: '4', toolName: 'Read', invalid: true },
        ];
        expect([...deferredToolsCalled(calls, catalog, new Set(['Bash'])).entries()]).toEqual([['4', 'Read']]);
        const msgs = [{ role: 'user', content: 'x' }];
        expect(noteDeferredToolsLoaded(msgs, new Map([['4', 'Read']]))).toBe(msgs);
    });
});
