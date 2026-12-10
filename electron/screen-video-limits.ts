// The remote screen's video limits for a viewer (screen-live.ts), after
// Airhand's fit.ts and presets.ts: a viewer that says how big it shows the
// picture and which preset it wants gets no more pixels, frames or bits
// than that; one that says nothing gets the fixed limits of old.

// Chromium's own display capture is scaled to fit this box before encoding:
// the display's pixel size (a 2x screen included) up to this edge.
const VIDEO_MAX_EDGE = 2560;
const VIDEO_MAX_BITRATE = 12_000_000;
// Where the bandwidth estimate starts and bottoms out. WebRTC's default
// start (~300 kbit/s) was tuned for a webcam; a 1080p desktop needs a few
// Mbit/s for text to be legible, and a desktop that holds still never
// gives the estimator the traffic it needs to climb on its own.
const VIDEO_START_BITRATE = 4_000_000;
const VIDEO_MIN_BITRATE = 1_000_000;
// A viewer that says what it shows (Airhand's fit.ts / presets.ts): the
// picture's short edge never goes under this, the box never past 4K, and
// a size within 4% of the source's is the source's own (1:1, no scaling).
const VIDEO_MIN_SHORT = 360;
const VIDEO_CAP_LONG = 3840;
const VIDEO_CAP_SHORT = 2160;
const VIDEO_SNAP = 1.04;
const VIDEO_BACKGROUND_FPS = 5;

export interface ScreenVideoView {
    w: number;
    h: number;
}
export interface ScreenVideoQuality {
    fps?: number;
    kbps?: number;
    maxShort?: number;
    /** The viewer chose this picture to stay sharp: a slow link costs frames, not pixels. */
    hold?: boolean;
}
export interface ScreenVideoLimits {
    /** The capture box (both sides): the source's long edge, scaled. */
    edge: number;
    fps: number;
    maxBitrate: number;
    startBitrate: number;
    minBitrate: number;
}

const finite = (n: unknown): n is number => typeof n === 'number' && Number.isFinite(n) && n > 0;

export function parseVideoView(v: unknown): ScreenVideoView | undefined {
    if (!v || typeof v !== 'object') return undefined;
    const { w, h } = v as Record<string, unknown>;
    return finite(w) && finite(h) ? { w: Math.round(w), h: Math.round(h) } : undefined;
}

export function parseVideoQuality(q: unknown): ScreenVideoQuality | undefined {
    if (!q || typeof q !== 'object') return undefined;
    const { fps, kbps, maxShort, hold } = q as Record<string, unknown>;
    const out: ScreenVideoQuality = {};
    if (finite(fps)) out.fps = Math.min(120, Math.max(1, Math.round(fps)));
    if (finite(kbps)) out.kbps = Math.min(50_000, Math.max(300, Math.round(kbps)));
    if (typeof maxShort === 'number' && Number.isFinite(maxShort) && maxShort >= 0)
        out.maxShort = maxShort === 0 ? 0 : Math.max(VIDEO_MIN_SHORT, Math.round(maxShort));
    if (Object.keys(out).length === 0) return undefined;
    if (hold === true) out.hold = true;
    return out;
}

/**
 * The video's limits for a source of srcW×srcH pixels shown to a viewer.
 * With neither view nor quality: the fixed limits of old.
 */
export function videoLimits(srcW: number, srcH: number, view?: ScreenVideoView, quality?: ScreenVideoQuality, background = false): ScreenVideoLimits {
    const long = Math.max(srcW, srcH, 2);
    const short = Math.max(Math.min(srcW, srcH), 2);
    let edge: number;
    if (!view && !quality) {
        edge = Math.min(VIDEO_MAX_EDGE, Math.round(long));
    } else {
        let shortCap = quality?.maxShort ? quality.maxShort : Infinity;
        if (view) {
            const shown = short * Math.min(view.w / srcW, view.h / srcH);
            shortCap = Math.min(shortCap, Math.max(VIDEO_MIN_SHORT, Math.ceil(shown)));
        }
        let scale = Math.min(1, shortCap / short, VIDEO_CAP_LONG / long, VIDEO_CAP_SHORT / short);
        if (scale * VIDEO_SNAP >= 1 && long <= VIDEO_CAP_LONG && short <= VIDEO_CAP_SHORT) scale = 1;
        edge = Math.round(long * scale);
    }
    const maxBitrate = quality?.kbps ? quality.kbps * 1000 : VIDEO_MAX_BITRATE;
    const fps = background ? VIDEO_BACKGROUND_FPS : (quality?.fps ?? 30);
    const limits = {
        edge: Math.max(2, edge),
        fps,
        maxBitrate,
        startBitrate: Math.min(VIDEO_START_BITRATE, maxBitrate),
        minBitrate: Math.min(VIDEO_MIN_BITRATE, Math.round(maxBitrate / 2)),
    };
    if (quality?.hold && !background) {
        // A held picture: the estimate may not take the rate below half the preset's.
        limits.minBitrate = Math.round(maxBitrate / 2);
        limits.startBitrate = Math.max(limits.startBitrate, limits.minBitrate);
    }
    return limits;
}

/**
 * The widest picture a viewer's size and preset leave room for, when the
 * desktop grabs the pictures itself and hands them over (Linux, Windows):
 * the capture box of videoLimits as a width. Infinity when the viewer says
 * neither, so the grab keeps its own limits.
 */
export function viewerFrameWidth(srcW: number, srcH: number, view?: ScreenVideoView, quality?: ScreenVideoQuality): number {
    if (!view && !quality) return Infinity;
    if (!(srcW > 0) || !(srcH > 0)) return Infinity;
    const { edge } = videoLimits(srcW, srcH, view, quality);
    return Math.max(2, Math.round((edge * srcW) / Math.max(srcW, srcH)));
}

// Pictures grabbed and handed to the bridge (Linux, Windows), which paints
// them onto its canvas for H.264. A viewer that says nothing keeps the old
// 1920 box; one that picked a preset gets the preset's box (viewerFrameWidth,
// up to 4K), so Native is the screen's own pixels rather than a resampled
// half of them, and HD and Native take a JPEG that costs the text little
// before the second lossy step (X: @avk458, Omarchy blurry on Native).
const HANDED_RTC_MAX_WIDTH = 1920;
const HANDED_RTC_QUALITY = 0.8;
const HANDED_RTC_QUALITY_SHARP = 0.92;

/** The width and JPEG quality of a picture handed to the bridge once WebRTC carries it. */
export function handedRtcFrame(viewerWidth: number, quality?: ScreenVideoQuality): { maxWidth: number; quality: number } {
    const maxWidth = quality ? viewerWidth : Math.min(HANDED_RTC_MAX_WIDTH, viewerWidth);
    const sharp = quality !== undefined && (quality.maxShort === 0 || quality.maxShort === undefined || quality.maxShort >= 1440);
    return { maxWidth: Number.isFinite(maxWidth) ? maxWidth : HANDED_RTC_MAX_WIDTH, quality: sharp ? HANDED_RTC_QUALITY_SHARP : HANDED_RTC_QUALITY };
}
