import { describe, expect, it } from 'vitest';
import { streamText, wrapLanguageModel } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';

import { createHostedProviderToolMiddleware, rewriteHostedImageResult, sniffBase64ImageMediaType } from './hostedProviderTools';

/** A base64 PNG long enough to pass the "this is really an image" length floor. */
const PNG_BASE64 = `iVBORw0KGgo${'A'.repeat(2048)}`;

describe('sniffBase64ImageMediaType', () => {
    it('identifies the formats hosted image tools return', () => {
        expect(sniffBase64ImageMediaType(PNG_BASE64)).toBe('image/png');
        expect(sniffBase64ImageMediaType(`/9j/${'A'.repeat(2048)}`)).toBe('image/jpeg');
        expect(sniffBase64ImageMediaType(`R0lGODlh${'A'.repeat(2048)}`)).toBe('image/gif');
        expect(sniffBase64ImageMediaType(`UklGR${'A'.repeat(2048)}`)).toBe('image/webp');
    });

    it('ignores short strings and non-image payloads', () => {
        expect(sniffBase64ImageMediaType('iVBORw0KGgo')).toBeUndefined();
        expect(sniffBase64ImageMediaType(`ZZZZ${'A'.repeat(2048)}`)).toBeUndefined();
    });
});

describe('rewriteHostedImageResult', () => {
    const persist = (base64: string, mediaType: string) => `http://localhost:23001/api/gallery/cache/${base64.length}.${mediaType.split('/')[1]}`;

    it('swaps the base64 field for a persisted URL and keeps the rest', () => {
        const out = rewriteHostedImageResult({ result: PNG_BASE64, revised_prompt: 'a cat' }, persist);
        expect(out).toMatchObject({ revised_prompt: 'a cat', mime_type: 'image/png' });
        expect(out?.image_url).toContain('/api/gallery/cache/');
        expect(out).not.toHaveProperty('result');
        expect(JSON.stringify(out)).not.toContain(PNG_BASE64);
    });

    it('accepts a data: URL payload', () => {
        const out = rewriteHostedImageResult({ b64_json: `data:image/png;base64,${PNG_BASE64}` }, persist);
        expect(out?.mime_type).toBe('image/png');
        expect(out).not.toHaveProperty('b64_json');
    });

    it('leaves non-image results alone', () => {
        expect(rewriteHostedImageResult({ result: 'ok' }, persist)).toBeUndefined();
        expect(rewriteHostedImageResult('plain string', persist)).toBeUndefined();
        expect(rewriteHostedImageResult({ query: 'weather', results: [] }, persist)).toBeUndefined();
    });

    it('leaves the result untouched when persistence fails', () => {
        expect(rewriteHostedImageResult({ result: PNG_BASE64 }, () => undefined)).toBeUndefined();
    });
});

/** The exact chunk sequence the Responses adapter emits for `image_generation_call`. */
const hostedImageGenerationModel = () =>
    new MockLanguageModelV3({
        doStream: async () => ({
            stream: new ReadableStream({
                start(controller) {
                    controller.enqueue({ type: 'stream-start', warnings: [] });
                    controller.enqueue({
                        type: 'tool-call',
                        toolCallId: 'ig_1',
                        toolName: 'image_generation',
                        input: '{}',
                        providerExecuted: true,
                    });
                    controller.enqueue({
                        type: 'tool-result',
                        toolCallId: 'ig_1',
                        toolName: 'image_generation',
                        // Note: no `providerExecuted` — the provider spec has no such
                        // field on `tool-result`; the SDK stamps it on afterwards.
                        result: { result: PNG_BASE64 },
                    });
                    controller.enqueue({
                        type: 'finish',
                        finishReason: { unified: 'stop', raw: 'stop' },
                        usage: {
                            inputTokens: { total: 1, noCache: 1, cacheRead: undefined, cacheWrite: undefined },
                            outputTokens: { total: 1, text: 1, reasoning: undefined },
                        },
                    });
                    controller.close();
                },
            }),
        }),
    });

async function collectParts(model: Parameters<typeof streamText>[0]['model']) {
    const errors: unknown[] = [];
    const result = streamText({
        model,
        prompt: 'draw a cat',
        onError: e => {
            errors.push(e);
        },
    });
    const parts: Array<Record<string, unknown>> = [];
    for await (const part of result.toUIMessageStream()) parts.push(part as Record<string, unknown>);
    return { parts, errors };
}

describe('createHostedProviderToolMiddleware', () => {
    it('reproduces the bug without the middleware', async () => {
        const { parts } = await collectParts(hostedImageGenerationModel());
        // The SDK rejects the undeclared hosted call (NoSuchToolError, surfaced
        // to the UI as a masked "An error occurred." on the tool part) …
        expect(parts.filter(p => p.type === 'tool-input-error')).toHaveLength(1);
        expect(parts.filter(p => p.type === 'tool-output-error')).toHaveLength(1);
        // … while the megabyte payload still lands in the message as a raw
        // output the card can only show as "Large output".
        expect(JSON.stringify(parts)).toContain(PNG_BASE64);
    });

    it('passes the hosted call through as a dynamic tool and persists the image', async () => {
        const persisted: Array<{ mediaType: string; length: number }> = [];
        const model = wrapLanguageModel({
            model: hostedImageGenerationModel(),
            middleware: createHostedProviderToolMiddleware((base64, mediaType) => {
                persisted.push({ mediaType, length: base64.length });
                return 'http://localhost:23001/api/gallery/cache/abc123.png';
            }) as Parameters<typeof wrapLanguageModel>[0]['middleware'],
        });

        const { parts, errors } = await collectParts(model);

        expect(errors).toEqual([]);
        expect(parts.some(p => p.type === 'error')).toBe(false);

        const available = parts.filter(p => p.type === 'tool-output-available');
        expect(available).toHaveLength(1);
        expect(available[0].output).toMatchObject({
            image_url: 'http://localhost:23001/api/gallery/cache/abc123.png',
            mime_type: 'image/png',
        });
        expect(available[0].dynamic).toBe(true);

        expect(persisted).toEqual([{ mediaType: 'image/png', length: PNG_BASE64.length }]);
        // PM-196: no megabytes into the message (and from there SQLite / the WS broadcast).
        expect(JSON.stringify(parts)).not.toContain(PNG_BASE64);
    });

    it('leaves a declared tool call untouched', async () => {
        const seen: unknown[] = [];
        const middleware = createHostedProviderToolMiddleware(() => {
            seen.push('persist');
            return 'http://unused';
        });
        const params = { tools: [{ type: 'function', name: 'Read' }] } as never;
        const wrapped = await middleware.wrapStream!({
            doStream: async () => ({
                stream: new ReadableStream({
                    start(controller) {
                        controller.enqueue({ type: 'tool-call', toolCallId: 'c1', toolName: 'Read', input: '{}', providerExecuted: true });
                        controller.close();
                    },
                }),
            }),
            params,
            model: {} as never,
        } as never);

        const out: unknown[] = [];
        const reader = (wrapped.stream as ReadableStream<unknown>).getReader();
        for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            out.push(value);
        }
        expect(out).toEqual([{ type: 'tool-call', toolCallId: 'c1', toolName: 'Read', input: '{}', providerExecuted: true }]);
        expect(seen).toEqual([]);
    });
});
