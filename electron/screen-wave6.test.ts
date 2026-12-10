import { describe, expect, it } from 'vitest';
import { encodeBinaryScreenFrame, grabCaptureParams, SCREEN_BIN_FRAME_MARKER } from './screen-live';
import { parseVideoQuality, videoLimits } from './screen-video-limits';

describe('encodeBinaryScreenFrame', () => {
    it('packs 9-byte big-endian header followed by raw JPEG bytes', () => {
        const jpeg = Buffer.from([0xff, 0xd8, 0xff, 0xe0, 0x01, 0x02, 0xff, 0xd9]);
        const pkt = encodeBinaryScreenFrame(42, 3840, 2160, jpeg);
        expect(pkt.byteLength).toBe(9 + jpeg.byteLength);
        expect(pkt[0]).toBe(SCREEN_BIN_FRAME_MARKER);
        expect(pkt.readUInt32BE(1)).toBe(42);
        expect(pkt.readUInt16BE(5)).toBe(3840);
        expect(pkt.readUInt16BE(7)).toBe(2160);
        expect(pkt.subarray(9).equals(jpeg)).toBe(true);
    });
});

describe('grabCaptureParams (Linux/Omarchy quality presets)', () => {
    const fastTier = { maxWidth: 1280, quality: 0.55 };
    const slowTier = { maxWidth: 800, quality: 0.45 };

    it('lifts RTC capture up to 4K@0.95 for Native (Original) and 2560@0.92 for HD', () => {
        expect(grabCaptureParams({ rtcConnected: true, tier: fastTier, viewerWidth: 3840, qualityPreset: { maxShort: 0 } })).toEqual({
            maxWidth: 3840,
            quality: 0.95,
        });
        expect(grabCaptureParams({ rtcConnected: true, tier: fastTier, viewerWidth: 3840, qualityPreset: { maxShort: 1440 } })).toEqual({
            maxWidth: 2560,
            quality: 0.92,
        });
        expect(grabCaptureParams({ rtcConnected: true, tier: fastTier, viewerWidth: 3840, qualityPreset: { maxShort: 1080 } })).toEqual({
            maxWidth: 1920,
            quality: 0.88,
        });
    });

    it('lifts JPEG fallback on healthy tier 0 for Native/HD/1080p, and steps down on slow links', () => {
        expect(grabCaptureParams({ rtcConnected: false, tier: fastTier, viewerWidth: 3840, qualityPreset: { maxShort: 0 } })).toEqual({
            maxWidth: 2560,
            quality: 0.85,
        });
        expect(grabCaptureParams({ rtcConnected: false, tier: fastTier, viewerWidth: 3840, qualityPreset: { maxShort: 1440 } })).toEqual({
            maxWidth: 1920,
            quality: 0.78,
        });
        expect(grabCaptureParams({ rtcConnected: false, tier: fastTier, viewerWidth: 3840, qualityPreset: { maxShort: 1080 } })).toEqual({
            maxWidth: 1600,
            quality: 0.7,
        });
        // Congestion tier still protects slow links.
        expect(grabCaptureParams({ rtcConnected: false, tier: slowTier, viewerWidth: 3840, qualityPreset: { maxShort: 0 } })).toEqual({
            maxWidth: 800,
            quality: 0.45,
        });
    });

    it('honors ALMA_NO_LINUX_SHARP_CAPTURE legacyCaps rollback', () => {
        expect(grabCaptureParams({ rtcConnected: true, tier: fastTier, viewerWidth: 3840, qualityPreset: { maxShort: 0 }, legacyCaps: true })).toEqual({
            maxWidth: 1920,
            quality: 0.8,
        });
        expect(grabCaptureParams({ rtcConnected: false, tier: fastTier, viewerWidth: 3840, qualityPreset: { maxShort: 0 }, legacyCaps: true })).toEqual({
            maxWidth: 1280,
            quality: 0.55,
        });
    });

    it('a held preset keeps its size on a slow link; Automatic steps down (Discord: Axel Burks)', () => {
        const preset = parseVideoQuality({ fps: 60, kbps: 16000, maxShort: 1440, hold: true });
        expect(preset?.hold).toBe(true);
        expect(grabCaptureParams({ rtcConnected: false, tier: slowTier, viewerWidth: 3840, qualityPreset: preset })).toEqual({ maxWidth: 1920, quality: 0.78 });
        expect(grabCaptureParams({ rtcConnected: false, tier: slowTier, viewerWidth: 3840, qualityPreset: { ...preset, hold: false } }).maxWidth).toBe(800);
        const limits = videoLimits(2560, 1440, undefined, preset);
        expect(limits.minBitrate).toBe(8_000_000);
        expect(limits.startBitrate).toBeGreaterThanOrEqual(limits.minBitrate);
        expect(parseVideoQuality({ maxShort: 1080 })?.hold).toBeUndefined();
    });
});
