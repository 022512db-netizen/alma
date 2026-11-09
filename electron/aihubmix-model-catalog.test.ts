import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
    AIHUBMIX_MODEL_CATALOG_URL,
    getAihubmixModelCatalog,
    getAihubmixModelMetadata,
    parseAihubmixModelCatalog,
    resetAihubmixModelCatalogForTests,
} from './aihubmix-model-catalog';

const fixture = {
    data: [
        {
            model_id: 'deepseek-v4.1-flash',
            model_name: 'DeepSeek V4.1 Flash',
            desc: 'Native multimodal model',
            pricing: { input: 0.155, output: 0.62, cache_read: 0.0031 },
            types: 'llm',
            features: 'tools,function_calling,structured_outputs,thinking',
            input_modalities: 'text,image',
            output_modalities: 'text',
            endpoints: 'chat_completions,claude_api',
            context_length: 1_000_000,
            max_output: 384_000,
            reasoning: true,
            tool_call: true,
        },
        {
            model_id: 'future-image-generator',
            types: 'image_generation',
            input_modalities: ['text', 'image'],
            output_modalities: ['image'],
            endpoints: 'responses',
        },
        { id: 'legacy-row-without-model-id' },
    ],
};

describe('AIHubMix detailed model catalog', () => {
    beforeEach(() => resetAihubmixModelCatalogForTests());

    it('derives capabilities from provider metadata rather than model names', () => {
        const catalog = parseAihubmixModelCatalog(fixture);
        expect(catalog.size).toBe(2);
        expect(catalog.get('deepseek-v4.1-flash')).toMatchObject({
            id: 'deepseek-v4.1-flash',
            name: 'DeepSeek V4.1 Flash',
            endpoints: ['chat_completions', 'claude_api'],
            inputModalities: ['text', 'image'],
            capabilities: {
                vision: true,
                imageOutput: false,
                functionCalling: true,
                jsonMode: true,
                reasoning: true,
                streaming: true,
                contextWindow: 1_000_000,
                maxOutputTokens: 384_000,
                pricing: { input: 0.155, output: 0.62, cacheRead: 0.0031 },
            },
        });
        expect(catalog.get('future-image-generator')?.capabilities).toMatchObject({ vision: true, imageOutput: true, streaming: true });
    });

    it('deduplicates concurrent fetches and resolves model IDs case-insensitively', async () => {
        const fetchImpl = vi.fn(async () => new Response(JSON.stringify(fixture), { status: 200, headers: { 'content-type': 'application/json' } }));

        const [catalog, model] = await Promise.all([getAihubmixModelCatalog(fetchImpl), getAihubmixModelMetadata('DeepSeek-V4.1-Flash', fetchImpl)]);

        expect(fetchImpl).toHaveBeenCalledTimes(1);
        expect(fetchImpl).toHaveBeenCalledWith(
            AIHUBMIX_MODEL_CATALOG_URL,
            expect.objectContaining({ signal: expect.any(AbortSignal), headers: expect.objectContaining({ 'APP-Code': 'OJQA1051' }) })
        );
        expect(catalog.size).toBe(2);
        expect(model?.capabilities.vision).toBe(true);
    });

    it('backs off after a catalog failure instead of stalling every capability check', async () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
        const fetchImpl = vi.fn(async () => {
            throw new Error('offline');
        });

        await expect(getAihubmixModelCatalog(fetchImpl)).resolves.toEqual(new Map());
        await expect(getAihubmixModelCatalog(fetchImpl)).resolves.toEqual(new Map());
        expect(fetchImpl).toHaveBeenCalledTimes(1);
        warn.mockRestore();
    });

    it('gives up on a body that stalls after the headers instead of hanging every caller', async () => {
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] });
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
        try {
            const fetchImpl = vi.fn(
                async () =>
                    new Response(new ReadableStream({ start: c => c.enqueue(new TextEncoder().encode('{"data":[')) }), {
                        status: 200,
                        headers: { 'content-type': 'application/json' },
                    })
            );
            const pending = getAihubmixModelCatalog(fetchImpl);
            await vi.advanceTimersByTimeAsync(3_500);
            await expect(pending).resolves.toEqual(new Map());
            // Failure recorded: the next call does not start another doomed fetch.
            await expect(getAihubmixModelCatalog(fetchImpl)).resolves.toEqual(new Map());
            expect(fetchImpl).toHaveBeenCalledTimes(1);
        } finally {
            warn.mockRestore();
            vi.useRealTimers();
        }
    });
});
