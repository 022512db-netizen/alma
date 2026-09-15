import { describe, expect, it } from 'vitest';
import { generateText } from 'ai';
import { createOpenAICompatible } from '@ai-sdk/openai-compatible';
import { withStreamingFallback } from './streaming-fallback';

// A relay proxy that ignores `stream: false` and always answers SSE — the
// setup behind "tool model test says Selected tools: none but my proxy log
// shows a valid answer".
const sseChunks = (text: string) =>
    [
        {
            id: 'c1',
            object: 'chat.completion.chunk',
            created: 1,
            model: 'm',
            choices: [{ index: 0, delta: { role: 'assistant', content: text }, finish_reason: null }],
        },
        {
            id: 'c1',
            object: 'chat.completion.chunk',
            created: 1,
            model: 'm',
            choices: [{ index: 0, delta: {}, finish_reason: 'stop' }],
            usage: { prompt_tokens: 7, completion_tokens: 3, total_tokens: 10 },
        },
    ]
        .map(c => `data: ${JSON.stringify(c)}\n\n`)
        .join('') + 'data: [DONE]\n\n';

function makeModel(opts: { alwaysStream: boolean; onRequest?: (body: Record<string, unknown>) => void }) {
    const provider = createOpenAICompatible({
        name: 'relay',
        baseURL: 'https://relay.example/v1',
        apiKey: 'k',
        fetch: async (_input, init) => {
            const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
            opts.onRequest?.(body);
            if (opts.alwaysStream || body.stream === true) {
                return new Response(sseChunks('{"tools":["Bash"],"reasoning":"count dirs"}'), {
                    status: 200,
                    headers: { 'content-type': 'text/event-stream' },
                });
            }
            return new Response(
                JSON.stringify({
                    id: 'c1',
                    object: 'chat.completion',
                    created: 1,
                    model: 'm',
                    choices: [{ index: 0, message: { role: 'assistant', content: 'plain json' }, finish_reason: 'stop' }],
                    usage: { prompt_tokens: 7, completion_tokens: 3, total_tokens: 10 },
                }),
                { status: 200, headers: { 'content-type': 'application/json' } }
            );
        },
    });
    return withStreamingFallback(provider.chatModel('m'));
}

describe('withStreamingFallback', () => {
    it('replays a non-streaming call as streaming when the proxy answers SSE', async () => {
        const requests: Array<Record<string, unknown>> = [];
        const model = makeModel({ alwaysStream: true, onRequest: b => requests.push(b) });

        const result = await generateText({ model, prompt: 'how many folders?' });

        expect(result.text).toBe('{"tools":["Bash"],"reasoning":"count dirs"}');
        expect(result.finishReason).toBe('stop');
        expect(result.usage.inputTokens).toBe(7);
        expect(result.usage.outputTokens).toBe(3);
        expect(requests.map(r => r.stream)).toEqual([undefined, true]);
    });

    it('leaves well-behaved proxies alone (single request, no replay)', async () => {
        const requests: Array<Record<string, unknown>> = [];
        const model = makeModel({ alwaysStream: false, onRequest: b => requests.push(b) });

        const result = await generateText({ model, prompt: 'hi' });

        expect(result.text).toBe('plain json');
        expect(requests.map(r => r.stream)).toEqual([undefined]);
    });

    it('rethrows non-SSE failures untouched', async () => {
        const provider = createOpenAICompatible({
            name: 'relay',
            baseURL: 'https://relay.example/v1',
            apiKey: 'k',
            fetch: async () => new Response('{"error":{"message":"bad key"}}', { status: 401, headers: { 'content-type': 'application/json' } }),
        });
        const model = withStreamingFallback(provider.chatModel('m'));
        await expect(generateText({ model, prompt: 'hi' })).rejects.toThrow(/bad key|401|Unauthorized/i);
    });
});
