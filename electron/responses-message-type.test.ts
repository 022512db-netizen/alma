import { createOpenAI } from '@ai-sdk/openai';
import { describe, expect, it } from 'vitest';

import { withResponsesMessageType } from './responses-message-type';

function recorder() {
    const bodies: string[] = [];
    const fetchImpl = (async (_url: unknown, init?: RequestInit) => {
        bodies.push(String(init?.body));
        return new Response(JSON.stringify({ error: { message: 'stop here' } }), { status: 400, headers: { 'content-type': 'application/json' } });
    }) as typeof fetch;
    return { bodies, fetchImpl };
}

const prompt = [
    { role: 'user' as const, content: [{ type: 'text' as const, text: 'hi' }] },
    { role: 'assistant' as const, content: [{ type: 'text' as const, text: 'hello' }] },
    { role: 'user' as const, content: [{ type: 'text' as const, text: 'again' }] },
];

describe('withResponsesMessageType', () => {
    it('names an assistant item a message in what @ai-sdk/openai sends', async () => {
        const { bodies, fetchImpl } = recorder();
        const openai = createOpenAI({ apiKey: 'k', baseURL: 'http://127.0.0.1:1/v1', fetch: withResponsesMessageType(fetchImpl) });
        await expect(openai.responses('deepseek-v4.1-flash').doGenerate({ prompt } as never)).rejects.toThrow();
        const input = JSON.parse(bodies[0]).input;
        expect(input.map((i: { role: string; type?: string }) => [i.role, i.type])).toEqual([
            ['user', undefined],
            ['assistant', 'message'],
            ['user', undefined],
        ]);
        expect(input[1].content).toEqual([{ type: 'output_text', text: 'hello' }]);
    });

    it('leaves every other body as it was', async () => {
        const { bodies, fetchImpl } = recorder();
        const f = withResponsesMessageType(fetchImpl);
        const others = [
            '{"messages":[{"role":"assistant","content":"hello"}]}',
            '{"input":[{"role":"user","content":[]}]}',
            '{"input":"say \\"role\\":\\"assistant\\""}',
            'not json "role":"assistant"',
        ];
        for (const body of others) await f('http://x', { method: 'POST', body });
        expect(bodies).toEqual(others);
    });

    it('keeps an item that already has its type', async () => {
        const { bodies, fetchImpl } = recorder();
        const typed = { input: [{ type: 'message', role: 'assistant', content: [] }] };
        await withResponsesMessageType(fetchImpl)('http://x', { method: 'POST', body: JSON.stringify(typed) });
        expect(JSON.parse(bodies[0])).toEqual(typed);
    });
});
