import { describe, expect, it, vi } from 'vitest';
import {
    buildOpenRouterImageRequest,
    fetchOpenRouterModelCatalog,
    getOpenRouterApiCapabilities,
    mergeOpenRouterModelCatalogs,
    openRouterImageResponseToDataUrl,
} from './openrouter-images';

describe('OpenRouter image models', () => {
    it('merges the chat and image catalogs and preserves image capabilities', () => {
        const models = mergeOpenRouterModelCatalogs(
            [
                {
                    id: 'google/gemini-3.1-flash-image',
                    name: 'Gemini Flash Image',
                    context_length: 65_536,
                    architecture: { input_modalities: ['text'], output_modalities: ['text'] },
                },
            ],
            [
                {
                    id: 'microsoft/mai-image-2.6',
                    name: 'MAI Image 2.6',
                    architecture: { input_modalities: ['text', 'image'], output_modalities: ['image'] },
                },
                {
                    id: 'google/gemini-3.1-flash-image',
                    architecture: { input_modalities: ['text', 'image'], output_modalities: ['image'] },
                },
            ]
        );

        expect(models.map(model => model.id)).toEqual(['google/gemini-3.1-flash-image', 'microsoft/mai-image-2.6']);
        expect(models[0]).toMatchObject({
            name: 'Gemini Flash Image',
            context_length: 65_536,
            architecture: { input_modalities: ['text', 'image'], output_modalities: ['text', 'image'] },
        });
        expect(getOpenRouterApiCapabilities(models[1])).toEqual({ vision: true, imageOutput: true });
    });

    it('keeps working when an OpenRouter-compatible server has only the standard catalog', async () => {
        const fetcher = vi.fn(async (url: string) => {
            if (url.endsWith('/v1/models')) {
                return new Response(JSON.stringify({ data: [{ id: 'openai/gpt-4o' }] }), { status: 200 });
            }
            return new Response('Not found', { status: 404, statusText: 'Not Found' });
        });

        const result = await fetchOpenRouterModelCatalog(fetcher, 'https://example.test/v1/', { Authorization: 'Bearer test' });

        expect(fetcher).toHaveBeenCalledTimes(2);
        expect(result.models).toEqual([{ id: 'openai/gpt-4o' }]);
        expect(result.warnings).toHaveLength(1);
    });

    it('builds the new /images request shape and keeps the response media type', () => {
        expect(
            buildOpenRouterImageRequest({
                model: 'microsoft/mai-image-2.6-flash',
                prompt: 'draw a cloud',
                referenceImages: ['data:image/jpeg;base64,abc'],
                aspectRatio: '16:9',
            })
        ).toEqual({
            model: 'microsoft/mai-image-2.6-flash',
            prompt: 'draw a cloud',
            input_references: [{ type: 'image_url', image_url: { url: 'data:image/jpeg;base64,abc' } }],
            aspect_ratio: '16:9',
        });
        expect(openRouterImageResponseToDataUrl({ data: [{ b64_json: 'abc', media_type: 'image/webp' }] })).toBe('data:image/webp;base64,abc');
    });
});
