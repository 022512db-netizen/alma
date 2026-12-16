import { describe, expect, it, vi } from 'vitest';
import { externalizeToolImageBase64, rehydrateCachedToolImages, slimMessageImagesForRenderer } from './rendererMessagePayload';

describe('slimMessageImagesForRenderer', () => {
    it('replaces cached tool image bytes without mutating the durable message', () => {
        const row = {
            id: 'message-1',
            message: {
                id: 'assistant-1',
                role: 'assistant' as const,
                parts: [
                    { type: 'file' as const, mediaType: 'image/png', url: 'http://cache/file.png' },
                    {
                        type: 'tool-Screenshot',
                        state: 'output-available',
                        toolCallId: 'call-1',
                        input: {},
                        output: { is_image: true, mime_type: 'image/jpeg', image_base64: 'a'.repeat(100), content: 'Screenshot' },
                    },
                ],
            },
        };
        const resolve = vi.fn((index: number) => (index === 1 ? 'http://cache/tool.jpg' : undefined));

        const slimmed = slimMessageImagesForRenderer(row as any, resolve);

        expect(resolve).toHaveBeenCalledWith(1);
        expect((slimmed.message!.parts[1] as any).output).toEqual({
            is_image: true,
            mime_type: 'image/jpeg',
            image_url: 'http://cache/tool.jpg',
            content: 'Screenshot',
        });
        expect((row.message.parts[1] as any).output.image_base64).toHaveLength(100);
    });

    it('keeps base64 when no persisted image URL exists', () => {
        const row = {
            message: {
                id: 'assistant-1',
                role: 'assistant' as const,
                parts: [
                    {
                        type: 'tool-Read',
                        state: 'output-available',
                        toolCallId: 'call-1',
                        input: {},
                        output: { is_image: true, mime_type: 'image/png', image_base64: 'b'.repeat(100) },
                    },
                ],
            },
        };

        expect(slimMessageImagesForRenderer(row as any, () => undefined)).toBe(row);
    });

    it('externalizes durable tool images and rehydrates them only for the model', async () => {
        const message = {
            id: 'assistant-1',
            role: 'assistant' as const,
            parts: [
                {
                    type: 'tool-Screenshot',
                    state: 'output-available',
                    toolCallId: 'call-1',
                    input: {},
                    output: { is_image: true, mime_type: 'image/jpeg', image_base64: 'c'.repeat(100) },
                },
            ],
        };

        const externalized = externalizeToolImageBase64(message as any, () => 'tool-image.jpg');
        expect((externalized.parts[0] as any).output.image_base64).toBeUndefined();
        expect((externalized.parts[0] as any).output.image_cache_file).toBe('tool-image.jpg');
        expect((message.parts[0] as any).output.image_base64).toHaveLength(100);

        const [rehydrated] = await rehydrateCachedToolImages([externalized], async file => (file === 'tool-image.jpg' ? 'z'.repeat(100) : undefined));
        expect((rehydrated.parts[0] as any).output.image_base64).toHaveLength(100);
        expect((rehydrated.parts[0] as any).output.image_cache_file).toBeUndefined();
        expect((externalized.parts[0] as any).output.image_base64).toBeUndefined();
    });

    it('skips rehydration for tool parts excluded by shouldRehydrate', async () => {
        const message = {
            id: 'assistant-2',
            role: 'assistant' as const,
            parts: [
                {
                    type: 'tool-Read',
                    state: 'output-available',
                    toolCallId: 'call-read',
                    input: {},
                    output: { is_image: true, mime_type: 'image/png', image_cache_file: 'read-img.png', content: 'Image' },
                },
                {
                    type: 'tool-CustomRemovedTool',
                    state: 'output-available',
                    toolCallId: 'call-custom',
                    input: {},
                    output: { image_cache_file: 'custom-img.png', content: 'Custom' },
                },
                {
                    type: 'dynamic-tool',
                    toolName: 'unknown_dyn_tool',
                    state: 'output-available',
                    toolCallId: 'call-dyn',
                    input: {},
                    output: { image_cache_file: 'dyn-img.png' },
                },
            ],
        };

        const readCalls: string[] = [];
        const [rehydrated] = await rehydrateCachedToolImages(
            [message as any],
            async file => {
                readCalls.push(file);
                return 'z'.repeat(100);
            },
            toolName => toolName === 'Read'
        );

        expect(readCalls).toEqual(['read-img.png']);
        expect((rehydrated.parts[0] as any).output.image_base64).toHaveLength(100);
        expect((rehydrated.parts[0] as any).output.image_cache_file).toBeUndefined();
        expect((rehydrated.parts[1] as any).output.image_base64).toBeUndefined();
        expect((rehydrated.parts[1] as any).output.image_cache_file).toBe('custom-img.png');
        expect((rehydrated.parts[2] as any).output.image_base64).toBeUndefined();
        expect((rehydrated.parts[2] as any).output.image_cache_file).toBe('dyn-img.png');
    });
});
