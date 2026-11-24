import { describe, expect, it, vi } from 'vitest';

const saved: unknown[] = [];
vi.mock('./database-sqlite', () => ({
    databaseService: {
        saveAuxUsageRecord: (rec: unknown) => {
            saved.push(rec);
            return rec;
        },
    },
}));

import { generateText, streamText } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { flattenProviderUsage, withLlmSession, withUsageTracking } from './usage-tracking';
import { runInLlmSession } from './llm-session';

const usage = {
    inputTokens: { total: 120, noCache: 100, cacheRead: 20, cacheWrite: 0 },
    outputTokens: { total: 30, text: 25, reasoning: 5 },
};

describe('withUsageTracking', () => {
    it('flattens the provider usage shape into stored columns', () => {
        expect(flattenProviderUsage(usage)).toEqual({
            inputTokens: 120,
            outputTokens: 30,
            cachedInputTokens: 20,
            cacheWriteInputTokens: 0,
            reasoningTokens: 5,
            totalTokens: 150,
        });
        expect(flattenProviderUsage(undefined)).toBeNull();
        expect(
            flattenProviderUsage({
                inputTokens: { total: 0, noCache: 0, cacheRead: 0, cacheWrite: 0 },
                outputTokens: { total: undefined, text: undefined, reasoning: undefined },
            })
        ).toBeNull();
    });

    it('records one aux row per generateText call under the given purpose and model', async () => {
        saved.length = 0;
        const model = withUsageTracking(
            new MockLanguageModelV3({
                doGenerate: async () => ({
                    content: [{ type: 'text', text: 'hi' }],
                    finishReason: { unified: 'stop', raw: 'stop' },
                    usage,
                    warnings: [],
                }),
            }),
            { purpose: 'tool', modelString: 'zhipu:glm-4.5', threadId: 't1' }
        );
        const result = await generateText({ model, prompt: 'x' });
        expect(result.text).toBe('hi');
        expect(saved).toHaveLength(1);
        expect(saved[0]).toMatchObject({
            purpose: 'tool',
            model: 'zhipu:glm-4.5',
            threadId: 't1',
            usage: { inputTokens: 120, outputTokens: 30, totalTokens: 150 },
        });
    });

    it('records the finish part usage of a stream without altering the stream', async () => {
        saved.length = 0;
        const model = withUsageTracking(
            new MockLanguageModelV3({
                doStream: async () => ({
                    stream: new ReadableStream({
                        start(c) {
                            c.enqueue({ type: 'stream-start', warnings: [] });
                            c.enqueue({ type: 'text-start', id: '1' });
                            c.enqueue({ type: 'text-delta', id: '1', delta: 'hel' });
                            c.enqueue({ type: 'text-delta', id: '1', delta: 'lo' });
                            c.enqueue({ type: 'text-end', id: '1' });
                            c.enqueue({ type: 'finish', finishReason: { unified: 'stop', raw: 'stop' }, usage });
                            c.close();
                        },
                    }),
                }),
            }),
            { purpose: 'subagent', modelString: 'xai:grok-4' }
        );
        const result = streamText({ model, prompt: 'x' });
        expect(await result.text).toBe('hello');
        expect(saved).toHaveLength(1);
        expect(saved[0]).toMatchObject({ purpose: 'subagent', model: 'xai:grok-4', threadId: null, usage: { inputTokens: 120, outputTokens: 30 } });
    });

    it("names the turn's chat as x-session-id on side calls, keeping a caller's own", async () => {
        const seen: Array<Record<string, string | undefined> | undefined> = [];
        const model = withUsageTracking(
            new MockLanguageModelV3({
                doGenerate: async opts => {
                    seen.push(opts.headers);
                    return { content: [{ type: 'text', text: 'hi' }], finishReason: { unified: 'stop', raw: 'stop' }, usage, warnings: [] };
                },
            }),
            { purpose: 'tool', modelString: 'magpie:m' }
        );
        await runInLlmSession('thread-9', () => generateText({ model, prompt: 'x' }));
        await runInLlmSession('thread-9', () => generateText({ model, prompt: 'x', headers: { 'x-session-id': 'own' } }));
        await generateText({ model, prompt: 'x' });
        expect(seen[0]?.['x-session-id']).toBe('thread-9');
        expect(seen[1]?.['x-session-id']).toBe('own');
        expect(seen[2]?.['x-session-id']).toBeUndefined();
    });

    // Models handed out without usage tracking (main chat, subagents, direct
    // getAIModel callers) still name the session's chat, and record nothing.
    it('withLlmSession names the chat without writing a usage row', async () => {
        const before = saved.length;
        const seen: Array<Record<string, string | undefined> | undefined> = [];
        const model = withLlmSession(
            new MockLanguageModelV3({
                doGenerate: async opts => {
                    seen.push(opts.headers);
                    return { content: [{ type: 'text', text: 'hi' }], finishReason: { unified: 'stop', raw: 'stop' }, usage, warnings: [] };
                },
            })
        );
        await runInLlmSession('thread-7', () => generateText({ model, prompt: 'x' }));
        await generateText({ model, prompt: 'x' });
        expect(seen[0]?.['x-session-id']).toBe('thread-7');
        expect(seen[1]?.['x-session-id']).toBeUndefined();
        expect(saved.length).toBe(before);
    });
});
