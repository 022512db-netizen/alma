import { describe, expect, it } from 'vitest';
import { IAB_SCREENSHOT_MAX_HEIGHT, IAB_SCREENSHOT_MAX_PIXELS, IAB_SCREENSHOT_MAX_WIDTH, boundScreenshotSize } from './iabScreenshotBounds';

describe('in-app browser screenshot bounds', () => {
    it('keeps an ordinary viewport at native scale', () => {
        expect(boundScreenshotSize(1280, 720)).toEqual({
            sourceWidth: 1280,
            sourceHeight: 720,
            outputWidth: 1280,
            outputHeight: 720,
            scale: 1,
            bounded: false,
        });
    });

    it('bounds extremely tall full-page captures by dimensions and pixels', () => {
        const result = boundScreenshotSize(8000, 100000);
        expect(result.bounded).toBe(true);
        expect(result.outputWidth).toBeLessThanOrEqual(IAB_SCREENSHOT_MAX_WIDTH);
        expect(result.outputHeight).toBeLessThanOrEqual(IAB_SCREENSHOT_MAX_HEIGHT);
        expect(result.outputWidth * result.outputHeight).toBeLessThanOrEqual(IAB_SCREENSHOT_MAX_PIXELS);
    });
});
