/* eslint-disable @typescript-eslint/no-explicit-any -- test inspects raw JSON request bodies */
import { generateText } from 'ai';
import { describe, expect, it } from 'vitest';
import { createOpenaiCompatible } from './copilot-sdk/copilot-provider';

// 1x1 transparent PNG
const PNG_B64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==';
const PNG_DATA_URL = `data:image/png;base64,${PNG_B64}`;

function capture() {
    const bodies: any[] = [];
    const fetchImpl = (async (_input: any, init?: any) => {
        bodies.push(JSON.parse(String(init?.body)));
        // Not a valid model response — we only need the outgoing request body.
        return new Response(JSON.stringify({ error: { message: 'stop' } }), { status: 400, headers: { 'content-type': 'application/json' } });
    }) as typeof fetch;
    return { bodies, provider: createOpenaiCompatible({ baseURL: 'http://mock.test/v1', apiKey: 'x', fetch: fetchImpl }) };
}

const messages = [
    {
        role: 'user' as const,
        content: [
            { type: 'text' as const, text: 'what is this' },
            { type: 'file' as const, mediaType: 'image/png', data: PNG_DATA_URL },
            { type: 'file' as const, mediaType: 'image/png', data: Buffer.from(PNG_B64, 'base64') },
        ],
    },
];

describe('copilot-sdk file parts under AI SDK 7 tagged data', () => {
    it('responses API sends a valid base64 image data URL', async () => {
        const { bodies, provider } = capture();
        // Expected to reject: the mock returns 400 after we've captured the body.
        await generateText({ model: provider.responses('gpt-test'), messages, maxRetries: 0 }).catch(() => undefined);
        const parts = bodies[0].input[0].content.filter((p: any) => p.type === 'input_image');
        expect(parts).toHaveLength(2);
        for (const p of parts) expect(p.image_url).toBe(PNG_DATA_URL);
    });

    it('chat completions API sends a valid base64 image data URL', async () => {
        const { bodies, provider } = capture();
        // Expected to reject: the mock returns 400 after we've captured the body.
        await generateText({ model: provider.chat('gpt-test'), messages, maxRetries: 0 }).catch(() => undefined);
        const parts = bodies[0].messages[0].content.filter((p: any) => p.type === 'image_url');
        expect(parts).toHaveLength(2);
        for (const p of parts) expect(p.image_url.url).toBe(PNG_DATA_URL);
    });
});

describe('unwrapFilePartData', () => {
    it('unwraps AI SDK 7 tagged data / url shapes', async () => {
        const { unwrapFilePartData } = await import('./file-part-data');
        expect(unwrapFilePartData({ type: 'data', data: PNG_B64 })).toBe(PNG_B64);
        const bytes = new Uint8Array([1, 2, 3]);
        expect(unwrapFilePartData({ type: 'data', data: bytes })).toBe(bytes);
        expect(unwrapFilePartData({ type: 'url', url: new URL('https://x.test/a.png') })).toBeInstanceOf(URL);
        expect(unwrapFilePartData(PNG_DATA_URL)).toBe(PNG_DATA_URL);
    });
});
