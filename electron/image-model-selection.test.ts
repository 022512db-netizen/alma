import { describe, expect, it } from 'vitest';
import { isImageModelForPicker } from './image-model-selection';
import { getModelCapabilitiesForApiSync } from './model-capabilities';

describe('isImageModelForPicker', () => {
    it('includes manually added models when imageOutput is enabled', () => {
        expect(isImageModelForPicker('vendor/custom-renderer', { imageOutput: true })).toBe(true);
    });

    it('recognizes manually entered Microsoft MAI image model ids', () => {
        expect(isImageModelForPicker('microsoft/mai-image-2.6')).toBe(true);
        expect(isImageModelForPicker('microsoft/mai-image-2.6-flash')).toBe(true);
        expect(getModelCapabilitiesForApiSync('microsoft/mai-image-2.6', 'openrouter').imageOutput).toBe(true);
    });

    it('does not include a normal chat model without image output', () => {
        expect(isImageModelForPicker('openai/gpt-4o', { imageOutput: false })).toBe(false);
    });
});
