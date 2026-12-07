import { describe, expect, it } from 'vitest';
import { handedRtcFrame, parseVideoQuality, parseVideoView, videoLimits, viewerFrameWidth } from './screen-video-limits';

describe('videoLimits', () => {
    it('keeps the fixed limits for a viewer that says nothing', () => {
        expect(videoLimits(3024, 1964)).toEqual({ edge: 2560, fps: 30, maxBitrate: 12_000_000, startBitrate: 4_000_000, minBitrate: 1_000_000 });
        expect(videoLimits(1920, 1080).edge).toBe(1920);
    });

    it('sizes the picture to the view it is shown in, short edge at least 360', () => {
        // A phone showing a 3024x1964 Mac 1179 px wide: 1179 x 766.
        expect(videoLimits(3024, 1964, { w: 1179, h: 2000 }).edge).toBe(1179);
        expect(videoLimits(3024, 1964, { w: 300, h: 200 }).edge).toBe(Math.round(3024 * (360 / 1964)));
    });

    it('caps by the preset and 4K, and snaps to 1:1 within 4%', () => {
        const hd = videoLimits(3024, 1964, undefined, { fps: 60, kbps: 16_000, maxShort: 1440 });
        expect(hd).toEqual({ edge: Math.round(3024 * (1440 / 1964)), fps: 60, maxBitrate: 16_000_000, startBitrate: 4_000_000, minBitrate: 1_000_000 });
        expect(videoLimits(5120, 2880, undefined, { maxShort: 0 }).edge).toBe(3840);
        expect(videoLimits(1920, 1080, { w: 1900, h: 1060 }).edge).toBe(1920);
        const saver = videoLimits(1920, 1080, undefined, { kbps: 1200, maxShort: 720 });
        expect(saver.startBitrate).toBe(1_200_000);
        expect(saver.minBitrate).toBe(600_000);
    });

    it('drops to 5 fps in the background', () => {
        expect(videoLimits(1920, 1080, undefined, { fps: 60 }, true).fps).toBe(5);
    });
});

describe('parse', () => {
    it('takes only sane values', () => {
        expect(parseVideoView({ w: 100.4, h: 50 })).toEqual({ w: 100, h: 50 });
        expect(parseVideoView({ w: -1, h: 50 })).toBeUndefined();
        expect(parseVideoQuality({ fps: 500, kbps: 10, maxShort: 100 })).toEqual({ fps: 120, kbps: 300, maxShort: 360 });
        expect(parseVideoQuality({ maxShort: 0 })).toEqual({ maxShort: 0 });
        expect(parseVideoQuality('x')).toBeUndefined();
    });
});

describe('viewerFrameWidth', () => {
    it('leaves the grab alone for a viewer that says nothing', () => {
        expect(viewerFrameWidth(2560, 1440)).toBe(Infinity);
        expect(viewerFrameWidth(0, 0, undefined, { maxShort: 720 })).toBe(Infinity);
    });

    it('narrows a handed-over picture to the preset (Linux: the quality switch)', () => {
        expect(viewerFrameWidth(2560, 1440, undefined, { maxShort: 720 })).toBe(1280);
        expect(viewerFrameWidth(2560, 1440, undefined, { maxShort: 1080 })).toBe(1920);
        // Original: the source's own size.
        expect(viewerFrameWidth(2560, 1440, undefined, { maxShort: 0 })).toBe(2560);
        // A portrait screen: the width is the short side.
        expect(viewerFrameWidth(1080, 1920, undefined, { maxShort: 720 })).toBe(720);
    });

    it('narrows it to the view it is shown in', () => {
        expect(viewerFrameWidth(1920, 1080, { w: 1179, h: 2000 })).toBe(1180);
    });
});

describe('handedRtcFrame', () => {
    it('keeps the 1920 box for a viewer that says nothing', () => {
        expect(handedRtcFrame(Infinity)).toEqual({ maxWidth: 1920, quality: 0.8 });
        expect(handedRtcFrame(1280)).toEqual({ maxWidth: 1280, quality: 0.8 });
    });

    it('gives Native the screen its own pixels, sharp (X: @avk458)', () => {
        // A 4K Omarchy laptop at scale 2: 1920 logical, 3840 pixels.
        const w = viewerFrameWidth(3840, 2160, undefined, { maxShort: 0 });
        expect(handedRtcFrame(w, { maxShort: 0 })).toEqual({ maxWidth: 3840, quality: 0.92 });
        expect(handedRtcFrame(viewerFrameWidth(2880, 1920, undefined, { maxShort: 1440 }), { maxShort: 1440 })).toEqual({ maxWidth: 2160, quality: 0.92 });
    });

    it('holds the smaller presets to their box', () => {
        const w = viewerFrameWidth(3840, 2160, undefined, { maxShort: 720 });
        expect(handedRtcFrame(w, { maxShort: 720 })).toEqual({ maxWidth: 1280, quality: 0.8 });
    });
});
