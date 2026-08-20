import { describe, it, expect } from 'vitest';
import {
    CAPTURE_MAX_PADDING,
    DEFAULT_CAPTURE_OPTIONS,
    backgroundFromHeadlessString,
    captureCornerRadius,
    computeComposeLayout,
    computeComposedWindowPlacement,
    computeCoverRect,
    computeNativeComposeLayout,
    computeViewportToImageTransform,
    findOpaqueBounds,
    mapViewportRectToImage,
    normalizeCaptureOptions,
} from './windowCapture';

describe('computeCoverRect', () => {
    it('covers a wider target by cropping vertically', () => {
        // 100x100 image into 200x100 target → scale 2, image becomes 200x200,
        // vertically centered with 50px cropped top and bottom.
        const rect = computeCoverRect(100, 100, 200, 100);
        expect(rect).toEqual({ x: 0, y: -50, width: 200, height: 200 });
    });

    it('covers a taller target by cropping horizontally', () => {
        const rect = computeCoverRect(100, 100, 100, 300);
        expect(rect).toEqual({ x: -100, y: 0, width: 300, height: 300 });
    });

    it('is an exact fit when aspect ratios match', () => {
        const rect = computeCoverRect(400, 300, 800, 600);
        expect(rect).toEqual({ x: 0, y: 0, width: 800, height: 600 });
    });

    it('degrades gracefully on zero-sized inputs', () => {
        expect(computeCoverRect(0, 0, 100, 100)).toEqual({ x: 0, y: 0, width: 100, height: 100 });
    });
});

describe('computeComposeLayout', () => {
    it('scales padding by the display scale factor', () => {
        const layout = computeComposeLayout({ imageWidth: 2000, imageHeight: 1000, scaleFactor: 2, padding: 64, cornerRadius: 26 });
        expect(layout.windowWidth).toBe(2000);
        expect(layout.windowHeight).toBe(1000);
        expect(layout.windowX).toBe(128);
        expect(layout.windowY).toBe(128);
        expect(layout.canvasWidth).toBe(2000 + 256);
        expect(layout.canvasHeight).toBe(1000 + 256);
        expect(layout.cornerRadius).toBe(52);
    });

    it('applies outputScale to every dimension for previews', () => {
        const full = computeComposeLayout({ imageWidth: 2000, imageHeight: 1000, scaleFactor: 2, padding: 64, cornerRadius: 26 });
        const half = computeComposeLayout({ imageWidth: 2000, imageHeight: 1000, scaleFactor: 2, padding: 64, cornerRadius: 26, outputScale: 0.5 });
        expect(half.canvasWidth).toBe(full.canvasWidth / 2);
        expect(half.canvasHeight).toBe(full.canvasHeight / 2);
        expect(half.windowWidth).toBe(full.windowWidth / 2);
        expect(half.cornerRadius).toBe(full.cornerRadius / 2);
    });

    it('clamps negative padding to zero', () => {
        const layout = computeComposeLayout({ imageWidth: 100, imageHeight: 100, scaleFactor: 1, padding: -20, cornerRadius: 12 });
        expect(layout.canvasWidth).toBe(100);
        expect(layout.windowX).toBe(0);
    });

    it('keeps the shadow inside the padding so it never hard-clips at the canvas edge', () => {
        const tight = computeComposeLayout({ imageWidth: 1000, imageHeight: 600, scaleFactor: 2, padding: 40, cornerRadius: 26 });
        expect(tight.shadowBlur).toBe(40 * 0.7 * 2);
        expect(tight.shadowOffsetY).toBe(40 * 0.25 * 2);
        const roomy = computeComposeLayout({ imageWidth: 1000, imageHeight: 600, scaleFactor: 2, padding: 160, cornerRadius: 26 });
        expect(roomy.shadowBlur).toBe(56 * 2);
        expect(roomy.shadowOffsetY).toBe(20 * 2);
        const none = computeComposeLayout({ imageWidth: 1000, imageHeight: 600, scaleFactor: 2, padding: 0, cornerRadius: 26 });
        expect(none.shadowBlur).toBe(0);
        expect(none.shadowOffsetY).toBe(0);
    });
});

describe('normalizeCaptureOptions', () => {
    it('returns defaults for garbage input', () => {
        expect(normalizeCaptureOptions(null)).toEqual(DEFAULT_CAPTURE_OPTIONS);
        expect(normalizeCaptureOptions(undefined)).toEqual(DEFAULT_CAPTURE_OPTIONS);
        expect(normalizeCaptureOptions('nope' as unknown as Record<string, never>)).toEqual(DEFAULT_CAPTURE_OPTIONS);
    });

    it('clamps padding into the allowed range', () => {
        expect(normalizeCaptureOptions({ padding: 10_000 }).padding).toBe(CAPTURE_MAX_PADDING);
        expect(normalizeCaptureOptions({ padding: -5 }).padding).toBe(0);
        expect(normalizeCaptureOptions({ padding: Number.NaN }).padding).toBe(DEFAULT_CAPTURE_OPTIONS.padding);
    });

    it('accepts each background kind and rejects malformed ones', () => {
        expect(normalizeCaptureOptions({ background: { kind: 'transparent' } }).background).toEqual({ kind: 'transparent' });
        expect(normalizeCaptureOptions({ background: { kind: 'wallpaper' } }).background).toEqual({ kind: 'wallpaper' });
        expect(normalizeCaptureOptions({ background: { kind: 'preset', id: 'canyon' } }).background).toEqual({ kind: 'preset', id: 'canyon' });
        expect(normalizeCaptureOptions({ background: { kind: 'preset', id: 'nope' } }).background).toEqual(DEFAULT_CAPTURE_OPTIONS.background);
        expect(normalizeCaptureOptions({ background: { kind: 'solid', color: '#123456' } }).background).toEqual({ kind: 'solid', color: '#123456' });
        expect(normalizeCaptureOptions({ background: { kind: 'solid' } as never }).background).toEqual(DEFAULT_CAPTURE_OPTIONS.background);
    });

    it('preserves explicit booleans', () => {
        expect(normalizeCaptureOptions({ redact: false }).redact).toBe(false);
        expect(normalizeCaptureOptions({ shadow: false }).shadow).toBe(false);
    });
});

describe('backgroundFromHeadlessString', () => {
    it('maps the reserved words', () => {
        expect(backgroundFromHeadlessString('transparent')).toEqual({ kind: 'transparent' });
        expect(backgroundFromHeadlessString('wallpaper')).toEqual({ kind: 'wallpaper' });
    });

    it('maps bundled preset ids', () => {
        expect(backgroundFromHeadlessString('sea')).toEqual({ kind: 'preset', id: 'sea' });
        expect(backgroundFromHeadlessString('mist')).toEqual({ kind: 'preset', id: 'mist' });
    });

    it('treats anything else as a solid color', () => {
        expect(backgroundFromHeadlessString('#1D1F24')).toEqual({ kind: 'solid', color: '#1D1F24' });
    });

    it('rejects non-strings', () => {
        expect(backgroundFromHeadlessString(undefined)).toBeNull();
        expect(backgroundFromHeadlessString(42)).toBeNull();
        expect(backgroundFromHeadlessString('')).toBeNull();
    });
});

describe('findOpaqueBounds', () => {
    function rgba(width: number, height: number, fill: (x: number, y: number) => number): Uint8ClampedArray {
        const data = new Uint8ClampedArray(width * height * 4);
        for (let y = 0; y < height; y++) {
            for (let x = 0; x < width; x++) {
                data[(y * width + x) * 4 + 3] = fill(x, y);
            }
        }
        return data;
    }

    it('finds the opaque window body inside a translucent shadow field', () => {
        // 10x8 image; opaque box at x∈[2,7], y∈[1,5]; everything else at a
        // shadow-like alpha of 60.
        const data = rgba(10, 8, (x, y) => (x >= 2 && x <= 7 && y >= 1 && y <= 5 ? 255 : 60));
        expect(findOpaqueBounds(data, 10, 8)).toEqual({ x: 2, y: 1, width: 6, height: 5 });
    });

    it('returns null when nothing is opaque (blank/denied capture)', () => {
        const data = rgba(6, 6, () => 40);
        expect(findOpaqueBounds(data, 6, 6)).toBeNull();
    });

    it('ignores anti-aliased edge pixels below the threshold', () => {
        const data = rgba(5, 1, x => [120, 249, 255, 250, 200][x]);
        expect(findOpaqueBounds(data, 5, 1)).toEqual({ x: 2, y: 0, width: 2, height: 1 });
    });
});

describe('computeNativeComposeLayout', () => {
    const windowRect = { x: 100, y: 60, width: 2000, height: 1200 };

    it('measures padding from the window body and offsets the shadow image accordingly', () => {
        const layout = computeNativeComposeLayout({ imageWidth: 2200, imageHeight: 1500, windowRect, scaleFactor: 2, padding: 64 });
        expect(layout.canvasWidth).toBe(2000 + 2 * 128);
        expect(layout.canvasHeight).toBe(1200 + 2 * 128);
        expect(layout.windowX).toBe(128);
        expect(layout.windowY).toBe(128);
        // The full image is placed so its window body lands at (pad, pad).
        expect(layout.imageX).toBe(128 - 100);
        expect(layout.imageY).toBe(128 - 60);
        expect(layout.imageWidth).toBe(2200);
        expect(layout.imageHeight).toBe(1500);
    });

    it('scales every dimension by outputScale for previews', () => {
        const full = computeNativeComposeLayout({ imageWidth: 2200, imageHeight: 1500, windowRect, scaleFactor: 2, padding: 64 });
        const half = computeNativeComposeLayout({ imageWidth: 2200, imageHeight: 1500, windowRect, scaleFactor: 2, padding: 64, outputScale: 0.5 });
        expect(half.canvasWidth).toBe(full.canvasWidth / 2);
        expect(half.windowWidth).toBe(full.windowWidth / 2);
        expect(half.imageWidth).toBe(full.imageWidth / 2);
    });
});

describe('captureCornerRadius', () => {
    it('matches the macOS window radius and a softer default elsewhere', () => {
        expect(captureCornerRadius(true)).toBe(26);
        expect(captureCornerRadius(false)).toBe(12);
    });
});

describe('computeViewportToImageTransform', () => {
    it('maps a fallback capture as viewport × scale factor', () => {
        const t = computeViewportToImageTransform({
            native: false,
            windowRect: null,
            imageWidth: 2400,
            imageHeight: 1600,
            viewportWidth: 1200,
            viewportHeight: 800,
        });
        expect(t).toEqual({ offsetX: 0, offsetY: 0, scaleX: 2, scaleY: 2, bounds: { x: 0, y: 0, width: 2400, height: 1600 } });
    });

    it('maps a native capture through its alpha-scanned window body', () => {
        const windowRect = { x: 100, y: 60, width: 2400, height: 1600 };
        const t = computeViewportToImageTransform({
            native: true,
            windowRect,
            imageWidth: 2600,
            imageHeight: 1800,
            viewportWidth: 1200,
            viewportHeight: 800,
        });
        expect(t.offsetX).toBe(100);
        expect(t.offsetY).toBe(60);
        expect(t.scaleX).toBe(2);
        expect(t.scaleY).toBe(2);
        expect(t.bounds).toBe(windowRect);
    });
});

describe('mapViewportRectToImage', () => {
    const transform = computeViewportToImageTransform({
        native: true,
        windowRect: { x: 100, y: 60, width: 2400, height: 1600 },
        imageWidth: 2600,
        imageHeight: 1800,
        viewportWidth: 1200,
        viewportHeight: 800,
    });

    it('offsets and scales a viewport region into image device px', () => {
        expect(mapViewportRectToImage({ x: 10, y: 20, width: 100, height: 50 }, transform)).toEqual({ x: 120, y: 100, width: 200, height: 100 });
    });

    it('clamps to the window body so redaction never bleeds onto the shadow alpha', () => {
        const mapped = mapViewportRectToImage({ x: -50, y: -50, width: 100, height: 100 }, transform);
        // Left/top halves fall outside the window body and are trimmed away.
        expect(mapped).toEqual({ x: 100, y: 60, width: 100, height: 100 });
    });

    it('returns null when nothing remains after clamping', () => {
        expect(mapViewportRectToImage({ x: -500, y: -500, width: 100, height: 100 }, transform)).toBeNull();
        expect(mapViewportRectToImage({ x: 10, y: 10, width: 0, height: 0 }, transform)).toBeNull();
    });
});

describe('computeComposedWindowPlacement', () => {
    it('agrees with computeComposeLayout for fallback captures', () => {
        const placement = computeComposedWindowPlacement({
            imageWidth: 2400,
            imageHeight: 1600,
            native: false,
            windowRect: null,
            scaleFactor: 2,
            viewportWidth: 1200,
            viewportHeight: 800,
            padding: 64,
            cornerRadius: 26,
        });
        const layout = computeComposeLayout({ imageWidth: 2400, imageHeight: 1600, scaleFactor: 2, padding: 64, cornerRadius: 26 });
        expect(placement.offsetX).toBe(layout.windowX);
        expect(placement.offsetY).toBe(layout.windowY);
        expect(placement.scaleX).toBe(2);
        expect(placement.scaleY).toBe(2);
        expect(placement.canvasWidth).toBe(layout.canvasWidth);
        expect(placement.canvasHeight).toBe(layout.canvasHeight);
    });

    it('agrees with computeNativeComposeLayout for native captures', () => {
        const windowRect = { x: 100, y: 60, width: 2400, height: 1600 };
        const placement = computeComposedWindowPlacement({
            imageWidth: 2600,
            imageHeight: 1800,
            native: true,
            windowRect,
            scaleFactor: 2,
            viewportWidth: 1200,
            viewportHeight: 800,
            padding: 64,
            cornerRadius: 26,
            outputScale: 0.5,
        });
        const layout = computeNativeComposeLayout({ imageWidth: 2600, imageHeight: 1800, windowRect, scaleFactor: 2, padding: 64, outputScale: 0.5 });
        expect(placement.offsetX).toBe(layout.windowX);
        expect(placement.offsetY).toBe(layout.windowY);
        expect(placement.scaleX).toBeCloseTo(layout.windowWidth / 1200);
        expect(placement.canvasWidth).toBe(layout.canvasWidth);
    });
});
