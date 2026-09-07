export const IAB_SCREENSHOT_MAX_WIDTH = 4_096;
export const IAB_SCREENSHOT_MAX_HEIGHT = 12_000;
export const IAB_SCREENSHOT_MAX_PIXELS = 16_000_000;

export interface BoundedScreenshotSize {
    sourceWidth: number;
    sourceHeight: number;
    outputWidth: number;
    outputHeight: number;
    scale: number;
    bounded: boolean;
}

/** Keep a CDP screenshot below renderer/model memory ceilings. */
export function boundScreenshotSize(width: number, height: number): BoundedScreenshotSize {
    const sourceWidth = Math.max(1, Number.isFinite(width) ? width : 1);
    const sourceHeight = Math.max(1, Number.isFinite(height) ? height : 1);
    const pixelScale = Math.sqrt(IAB_SCREENSHOT_MAX_PIXELS / (sourceWidth * sourceHeight));
    const scale = Math.min(1, IAB_SCREENSHOT_MAX_WIDTH / sourceWidth, IAB_SCREENSHOT_MAX_HEIGHT / sourceHeight, pixelScale);
    return {
        sourceWidth,
        sourceHeight,
        outputWidth: Math.max(1, Math.floor(sourceWidth * scale)),
        outputHeight: Math.max(1, Math.floor(sourceHeight * scale)),
        scale,
        bounded: scale < 1,
    };
}
