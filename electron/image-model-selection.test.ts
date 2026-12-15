import { describe, expect, it } from 'vitest';
import { isImageModelForPicker, pickAutoImageModel } from './image-model-selection';
import { isImageOnlyModelName } from './image-model-name';
import { getModelCapabilitiesForApiSync } from './model-capabilities';

describe('isImageModelForPicker', () => {
    it('includes manually added models when imageOutput is enabled', () => {
        expect(isImageModelForPicker('vendor/custom-renderer', { imageOutput: true })).toBe(true);
    });

    it('recognizes manually entered Microsoft MAI and Seedream image model ids', () => {
        expect(isImageModelForPicker('microsoft/mai-image-2.6')).toBe(true);
        expect(isImageModelForPicker('microsoft/mai-image-2.6-flash')).toBe(true);
        expect(getModelCapabilitiesForApiSync('microsoft/mai-image-2.6', 'openrouter').imageOutput).toBe(true);
        expect(isImageModelForPicker('custom/doubao-seedream-5.5')).toBe(true);
        expect(isImageOnlyModelName('custom/doubao-seedream-5.5')).toBe(true);
        expect(getModelCapabilitiesForApiSync('custom/doubao-seedream-5.5', 'custom').imageOutput).toBe(true);
    });
    // Discord (yuancjun): a custom provider whose namespace merely contained the
    // letters "imagen" sent every chat message down the image-generation path.
    it('treats imagen as a word, not a substring', () => {
        for (const id of ['aaimagenaa/qwen3-235b', 'teamimagenai/glm-4.6']) {
            expect(isImageModelForPicker(id)).toBe(false);
            expect(getModelCapabilitiesForApiSync(id, 'custom').imageOutput).not.toBe(true);
            expect(isImageOnlyModelName(id)).toBe(false);
        }
        for (const id of ['imagen-4.0-generate-001', 'google/imagen-4', 'imagen4-ultra']) {
            expect(isImageModelForPicker(id)).toBe(true);
            expect(getModelCapabilitiesForApiSync(id, 'custom').imageOutput).toBe(true);
            expect(isImageOnlyModelName(id)).toBe(true);
        }
    });

    it('does not include a normal chat model without image output', () => {
        expect(isImageModelForPicker('openai/gpt-4o', { imageOutput: false })).toBe(false);
    });
});

describe('pickAutoImageModel', () => {
    // The Gemini section of the picker is built first, so before this ranking was
    // lifted out of that branch a configured Google provider made Auto mean
    // "nano-banana", whatever else the user had enabled (alma-releases#65).
    it('prefers GPT Image 2.5 over the Gemini family, whatever the list order', () => {
        expect(pickAutoImageModel(['nano-banana-2', 'gemini-3-pro-image', 'openai:gpt-image-2.5'])).toBe('openai:gpt-image-2.5');
        expect(pickAutoImageModel(['openai:gpt-image-2.5', 'nano-banana-2'])).toBe('openai:gpt-image-2.5');
    });

    it('matches the id wherever the provider puts it', () => {
        expect(pickAutoImageModel(['nano-banana-2', 'openrouter:openai/gpt-image-2.5'])).toBe('openrouter:openai/gpt-image-2.5');
        expect(pickAutoImageModel(['nano-banana-2', 'aihubmix:GPT-Image-2.5'])).toBe('aihubmix:GPT-Image-2.5');
    });

    it('does not let the shorter id shadow the newer one', () => {
        expect(pickAutoImageModel(['openai:gpt-image-2', 'openai:gpt-image-2.5'])).toBe('openai:gpt-image-2.5');
    });

    it('keeps the previous Gemini order when no GPT Image model is enabled', () => {
        expect(pickAutoImageModel(['gemini-2.0-flash', 'nano-banana', 'nano-banana-2'])).toBe('nano-banana-2');
    });

    it('falls back to the first available model rather than nothing', () => {
        expect(pickAutoImageModel(['openrouter:microsoft/mai-image-2.6', 'custom:some-diffuser'])).toBe('openrouter:microsoft/mai-image-2.6');
        expect(pickAutoImageModel([])).toBeNull();
    });
});
