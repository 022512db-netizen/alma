import { describe, it, expect } from 'vitest';
import {
    CAPTURE_MAX_PADDING,
    DEFAULT_CAPTURE_OPTIONS,
    backgroundFromHeadlessString,
    captureCornerRadius,
    computeComposeLayout,
    computeCoverRect,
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

describe('captureCornerRadius', () => {
    it('matches the macOS window radius and a softer default elsewhere', () => {
        expect(captureCornerRadius(true)).toBe(26);
        expect(captureCornerRadius(false)).toBe(12);
    });
});
