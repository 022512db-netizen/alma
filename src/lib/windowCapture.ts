/**
 * Window Capture — renderer half of the "screenshot Alma beautifully" feature.
 *
 * We only ever capture our own BrowserWindow:
 *
 *   1. redact  — toggle CSS classes on <html> so sidebar thread titles render
 *                as skeleton bars (DOM-level redaction: pixel-perfect, no OCR,
 *                nothing to leak) and capture-time UI (the capture dialog
 *                itself, toasts) hides for the frame.
 *   2. capture — macOS: `screencapture -l` of our own window, so the native
 *                WindowServer shadow/edge is baked into the alpha; elsewhere
 *                (or if that fails) webContents.capturePage(), which needs no
 *                OS permission at all.
 *   3. compose — canvas: background (photo / color field / solid / custom
 *                wallpaper / transparent) + padding; native captures just get
 *                placed, fallback captures get rounded corners + a synthetic
 *                shadow.
 *
 * Kept UI-free so both the dialog and the headless (HTTP/CLI) bridge share
 * the exact same code path.
 */

import { collectRedactionCandidates } from './captureRedactionCandidates';

export type CaptureBackground = { kind: 'solid'; color: string } | { kind: 'preset'; id: string } | { kind: 'wallpaper' } | { kind: 'transparent' };

/**
 * Bundled backgrounds (public/capture-backgrounds/) — five real photographs
 * from the Unsplash dataset plus five generated soft color fields (the
 * Raycast-style blurred abstracts; see SOURCES.md next to the assets). The
 * id list lives here (pure, testable); the asset URLs live in
 * captureBackgrounds.ts, which the UI imports.
 */
export const CAPTURE_PRESET_IDS = ['sea', 'canyon', 'mist', 'highland', 'ocean', 'silver', 'azure', 'indigo', 'ember', 'graphite'] as const;

export function isCapturePresetId(id: unknown): id is (typeof CAPTURE_PRESET_IDS)[number] {
    return typeof id === 'string' && (CAPTURE_PRESET_IDS as readonly string[]).includes(id);
}

export interface CaptureOptions {
    /** Redact sidebar thread titles / workspace names before capturing. */
    redact: boolean;
    background: CaptureBackground;
    /** Padding around the window, in logical px. */
    padding: number;
    /** Draw a soft drop shadow under the window. */
    shadow: boolean;
}

/** The window bitmap: decoded capture, or a canvas with redactions baked in. */
export type CaptureBitmap = HTMLImageElement | HTMLCanvasElement;

export function captureBitmapSize(bitmap: CaptureBitmap): { width: number; height: number } {
    if ('naturalWidth' in bitmap) return { width: bitmap.naturalWidth, height: bitmap.naturalHeight };
    return { width: bitmap.width, height: bitmap.height };
}

/** How a redaction region obscures its pixels. */
export type RedactionStyle = 'mosaic' | 'blur' | 'solid';

export const DEFAULT_REDACTION_STYLE: RedactionStyle = 'mosaic';

/** An axis-aligned redaction rectangle in viewport (logical CSS px) coords. */
export interface RedactionRegion {
    x: number;
    y: number;
    width: number;
    height: number;
    /** Defaults to 'mosaic'. */
    style?: RedactionStyle;
    /** Bar color for the 'solid' style; defaults to DEFAULT_SOLID_REDACTION_COLOR. */
    color?: string;
}

/** An auto-detected redaction suggestion (content block in the viewport). */
export interface CandidateRegion extends RedactionRegion {
    /** Stable across retakes as long as the layout hasn't changed. */
    key: string;
}

export interface RawCapture {
    image: CaptureBitmap;
    /** Display scale factor of the captured bitmap (device px per logical px). */
    scaleFactor: number;
    /**
     * true when the bitmap is a macOS WindowServer capture: the native window
     * shadow, edge and corner radius are baked into the alpha, and
     * `windowRect` locates the opaque window body inside the image.
     */
    native: boolean;
    /** Device-px bounds of the opaque window inside `image` (native only). */
    windowRect: { x: number; y: number; width: number; height: number } | null;
    /** Logical viewport size at capture time — the coordinate space of regions. */
    viewportWidth: number;
    viewportHeight: number;
    /** Auto-detected redactable content blocks, collected at capture time. */
    candidates: CandidateRegion[];
}

/** Starting color for the free-form solid picker. */
export const DEFAULT_CAPTURE_SOLID_COLOR = '#2B3440';

export const DEFAULT_CAPTURE_OPTIONS: CaptureOptions = {
    redact: true,
    background: { kind: 'preset', id: 'sea' },
    padding: 64,
    shadow: true,
};

export const CAPTURE_MIN_PADDING = 0;
export const CAPTURE_MAX_PADDING = 160;

/**
 * Corner radius applied to the window bitmap, in logical px. On macOS the
 * window content already carries a rounded alpha edge at the window radius
 * (transparent window, Layout.tsx paints --window-radius); clipping at the same radius
 * re-crisps the anti-aliased edge against the new background. On
 * Windows/Linux the bitmap is square, so this *creates* the rounded look.
 */
export function captureCornerRadius(isMac: boolean): number {
    return isMac ? macWindowRadius() : 12;
}

let cachedMacWindowRadius: number | null = null;

/**
 * The macOS window corner radius the page is drawn with (--window-radius).
 *
 * Read once and cached: it only depends on the class the preload stamps
 * before the page paints. Components call this during render, and
 * getComputedStyle().getPropertyValue() on a dirty document forces a full
 * synchronous style recalc — while a reply streamed, WindowCaptureHost's
 * re-renders made this the most expensive component in the CPU profile
 * (~17 ms of forced recalc per call, ~1/s).
 */
export function macWindowRadius(): number {
    if (cachedMacWindowRadius !== null) return cachedMacWindowRadius;
    if (typeof document === 'undefined') return 26;
    const v = Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--window-radius'));
    if (!(v > 0)) return 26;
    cachedMacWindowRadius = v;
    return v;
}

const CAPTURING_CLASS = 'alma-capturing';
const REDACT_CLASS = 'alma-capture-redact';
const PREFS_STORAGE_KEY = 'alma-window-capture-prefs';

/**
 * Wait for the next paint — with a timeout fallback: when the window is
 * hidden/occluded the compositor is throttled and requestAnimationFrame may
 * never fire, which would wedge the whole pipeline (and its in-flight flag)
 * forever. Styles still recalc synchronously, so falling through after the
 * timeout is safe; at worst the capture reads the last presented frame.
 */
function nextFrame(timeoutMs = 120): Promise<void> {
    return new Promise(resolve => {
        let done = false;
        const finish = () => {
            if (!done) {
                done = true;
                resolve();
            }
        };
        requestAnimationFrame(() => finish());
        setTimeout(finish, timeoutMs);
    });
}

/** Overall deadline for one raw capture (guards the in-flight flag). */
const RAW_CAPTURE_TIMEOUT_MS = 10_000;

function withTimeout<T>(promise: Promise<T>, ms: number, message: string): Promise<T> {
    return new Promise<T>((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error(message)), ms);
        promise.then(
            value => {
                clearTimeout(timer);
                resolve(value);
            },
            error => {
                clearTimeout(timer);
                reject(error);
            }
        );
    });
}

function decodeImage(dataUrl: string): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
        const image = new Image();
        image.onload = () => resolve(image);
        image.onerror = () => reject(new Error('Failed to decode captured image'));
        image.src = dataUrl;
    });
}

let captureInFlight = false;

/** Locate the opaque window body inside a decoded native capture. */
function scanWindowRect(image: HTMLImageElement): { x: number; y: number; width: number; height: number } | null {
    const canvas = document.createElement('canvas');
    canvas.width = image.naturalWidth;
    canvas.height = image.naturalHeight;
    const ctx = canvas.getContext('2d', { willReadFrequently: true });
    if (!ctx) return null;
    ctx.drawImage(image, 0, 0);
    const data = ctx.getImageData(0, 0, canvas.width, canvas.height).data;
    const rect = findOpaqueBounds(data, canvas.width, canvas.height);
    // Sanity: the window must dominate the capture. A blank/denied capture
    // (or one where alpha never saturates) fails this and we fall back.
    if (!rect || rect.width < canvas.width * 0.3 || rect.height < canvas.height * 0.3) return null;
    return rect;
}

/**
 * Take a raw capture of this window with redaction classes applied for the
 * duration of the shot. The classes are guaranteed to be removed afterwards,
 * even on failure — a stuck redaction class would silently skeleton the live
 * sidebar.
 */
export async function captureWindowRaw({ redact }: { redact: boolean }): Promise<RawCapture> {
    if (!window.windowCapture?.capturePage) {
        throw new Error('Window capture is unavailable in this environment');
    }
    if (captureInFlight) {
        throw new Error('A window capture is already in progress');
    }
    captureInFlight = true;
    const root = document.documentElement;
    try {
        // Lift background throttling first: if this window is occluded, its
        // compositor is paused and the frame-waits below would only hit
        // their timeout fallback (risking a stale, un-redacted frame).
        await window.windowCapture.begin?.().catch(() => {});
        root.classList.add(CAPTURING_CLASS);
        if (redact) root.classList.add(REDACT_CLASS);
        // Two frames: one for the class-driven style flush to be painted, one
        // so the compositor has presented that paint before capturePage reads
        // the backing store.
        await nextFrame();
        await nextFrame();
        // Collect region-redaction suggestions from the live DOM at the same
        // moment the frame is captured, so their rects match the pixels.
        const viewportWidth = window.innerWidth;
        const viewportHeight = window.innerHeight;
        let candidates: CandidateRegion[] = [];
        try {
            candidates = collectRedactionCandidates(viewportWidth, viewportHeight);
        } catch (error) {
            console.warn('[WindowCapture] candidate collection failed:', error);
        }
        let result = await withTimeout(window.windowCapture.capturePage(), RAW_CAPTURE_TIMEOUT_MS, 'Window capture timed out');
        if (!result.ok || !result.dataUrl) {
            throw new Error(result.error || 'Window capture failed');
        }
        let image = await decodeImage(result.dataUrl);
        let windowRect: RawCapture['windowRect'] = null;
        let native = result.native === true;
        if (native) {
            windowRect = scanWindowRect(image);
            if (!windowRect) {
                // Native capture came back unusable (typically Screen
                // Recording denied) — retake through capturePage.
                native = false;
                result = await withTimeout(window.windowCapture.capturePage({ preferNative: false }), RAW_CAPTURE_TIMEOUT_MS, 'Window capture timed out');
                if (!result.ok || !result.dataUrl) {
                    throw new Error(result.error || 'Window capture failed');
                }
                image = await decodeImage(result.dataUrl);
            }
        }
        return {
            image,
            scaleFactor: result.scaleFactor && result.scaleFactor > 0 ? result.scaleFactor : 1,
            native,
            windowRect,
            viewportWidth,
            viewportHeight,
            candidates,
        };
    } finally {
        root.classList.remove(CAPTURING_CLASS);
        root.classList.remove(REDACT_CLASS);
        captureInFlight = false;
    }
}

/**
 * Bounding box of effectively-opaque pixels in RGBA data. A native window
 * capture is a large translucent shadow field with the fully-opaque window
 * body in the middle; this locates that body so padding can be measured from
 * the window instead of the shadow's outer reaches. Returns null when
 * nothing opaque is found (e.g. Screen Recording denied → blank capture),
 * which callers treat as "native capture failed".
 */
export function findOpaqueBounds(
    data: Uint8Array | Uint8ClampedArray,
    width: number,
    height: number,
    alphaThreshold = 250
): { x: number; y: number; width: number; height: number } | null {
    let minX = width;
    let minY = height;
    let maxX = -1;
    let maxY = -1;
    for (let y = 0; y < height; y++) {
        const rowStart = y * width * 4;
        for (let x = 0; x < width; x++) {
            if (data[rowStart + x * 4 + 3] >= alphaThreshold) {
                if (x < minX) minX = x;
                if (x > maxX) maxX = x;
                if (y < minY) minY = y;
                if (y > maxY) maxY = y;
            }
        }
    }
    if (maxX < 0) return null;
    return { x: minX, y: minY, width: maxX - minX + 1, height: maxY - minY + 1 };
}

/**
 * Cover-fit rectangle: scale `imageWidth × imageHeight` so it fully covers
 * `targetWidth × targetHeight`, centered, preserving aspect ratio.
 */
export function computeCoverRect(
    imageWidth: number,
    imageHeight: number,
    targetWidth: number,
    targetHeight: number
): { x: number; y: number; width: number; height: number } {
    if (imageWidth <= 0 || imageHeight <= 0 || targetWidth <= 0 || targetHeight <= 0) {
        return { x: 0, y: 0, width: targetWidth, height: targetHeight };
    }
    const scale = Math.max(targetWidth / imageWidth, targetHeight / imageHeight);
    const width = imageWidth * scale;
    const height = imageHeight * scale;
    return { x: (targetWidth - width) / 2, y: (targetHeight - height) / 2, width, height };
}

export interface ComposeLayout {
    canvasWidth: number;
    canvasHeight: number;
    windowX: number;
    windowY: number;
    windowWidth: number;
    windowHeight: number;
    cornerRadius: number;
    shadowBlur: number;
    shadowOffsetY: number;
}

/**
 * All device-pixel geometry for a composition. Pure — unit-tested separately
 * from the canvas drawing.
 */
export function computeComposeLayout(params: {
    imageWidth: number;
    imageHeight: number;
    scaleFactor: number;
    padding: number;
    cornerRadius: number;
    /** Extra output scale on top of the source pixels (e.g. 0.25 for previews). */
    outputScale?: number;
}): ComposeLayout {
    const outputScale = params.outputScale && params.outputScale > 0 ? params.outputScale : 1;
    const scale = params.scaleFactor * outputScale;
    const windowWidth = Math.round(params.imageWidth * outputScale);
    const windowHeight = Math.round(params.imageHeight * outputScale);
    const padding = Math.max(0, params.padding);
    const pad = Math.round(padding * scale);
    return {
        canvasWidth: windowWidth + pad * 2,
        canvasHeight: windowHeight + pad * 2,
        windowX: pad,
        windowY: pad,
        windowWidth,
        windowHeight,
        cornerRadius: Math.round(params.cornerRadius * scale),
        // The shadow must fade out INSIDE the padding: a fixed-size shadow
        // gets hard-clipped at the canvas edge whenever the padding is
        // smaller than the blur radius, which reads as a glitch. Scaling
        // both blur and offset with the padding keeps the falloff natural at
        // every slider position (and padding 0 naturally means no shadow).
        shadowBlur: Math.round(Math.min(56, padding * 0.7) * scale),
        shadowOffsetY: Math.round(Math.min(20, padding * 0.25) * scale),
    };
}

export interface NativeComposeLayout {
    canvasWidth: number;
    canvasHeight: number;
    /** Where the full (shadow-inclusive) image lands on the canvas. */
    imageX: number;
    imageY: number;
    imageWidth: number;
    imageHeight: number;
    /** Where the opaque window body lands (== padding offset). */
    windowX: number;
    windowY: number;
    windowWidth: number;
    windowHeight: number;
}

/**
 * Geometry for compositing a native (shadow-inclusive) capture: padding is
 * measured from the opaque window body; the baked shadow spills into the
 * padding and is clipped at the canvas edge, where its alpha is already
 * near-zero. Pure — unit-tested.
 */
export function computeNativeComposeLayout(params: {
    imageWidth: number;
    imageHeight: number;
    windowRect: { x: number; y: number; width: number; height: number };
    scaleFactor: number;
    padding: number;
    outputScale?: number;
}): NativeComposeLayout {
    const outputScale = params.outputScale && params.outputScale > 0 ? params.outputScale : 1;
    const pad = Math.round(Math.max(0, params.padding) * params.scaleFactor * outputScale);
    const windowWidth = Math.round(params.windowRect.width * outputScale);
    const windowHeight = Math.round(params.windowRect.height * outputScale);
    return {
        canvasWidth: windowWidth + pad * 2,
        canvasHeight: windowHeight + pad * 2,
        imageX: Math.round(pad - params.windowRect.x * outputScale),
        imageY: Math.round(pad - params.windowRect.y * outputScale),
        imageWidth: Math.round(params.imageWidth * outputScale),
        imageHeight: Math.round(params.imageHeight * outputScale),
        windowX: pad,
        windowY: pad,
        windowWidth,
        windowHeight,
    };
}

/** Affine map from viewport (logical CSS px) into raw-capture-image device px. */
export interface ViewportToImageTransform {
    offsetX: number;
    offsetY: number;
    scaleX: number;
    scaleY: number;
    /** The window body inside the image — regions are clamped to it so a
     *  redaction can never smear onto a native capture's shadow alpha. */
    bounds: { x: number; y: number; width: number; height: number };
}

/**
 * Where the viewport's pixels live inside the raw capture. Native captures
 * locate the window body via the alpha-scanned windowRect; fallback captures
 * are exactly the viewport times the display scale factor. Pure — tested.
 */
export function computeViewportToImageTransform(params: {
    native: boolean;
    windowRect: { x: number; y: number; width: number; height: number } | null;
    imageWidth: number;
    imageHeight: number;
    viewportWidth: number;
    viewportHeight: number;
}): ViewportToImageTransform {
    const vw = Math.max(1, params.viewportWidth);
    const vh = Math.max(1, params.viewportHeight);
    if (params.native && params.windowRect) {
        const rect = params.windowRect;
        return { offsetX: rect.x, offsetY: rect.y, scaleX: rect.width / vw, scaleY: rect.height / vh, bounds: rect };
    }
    return {
        offsetX: 0,
        offsetY: 0,
        scaleX: params.imageWidth / vw,
        scaleY: params.imageHeight / vh,
        bounds: { x: 0, y: 0, width: params.imageWidth, height: params.imageHeight },
    };
}

/** Map a viewport region into image device px, clamped to the window body.
 *  Returns null when nothing remains after clamping. Pure — tested. */
export function mapViewportRectToImage(
    region: RedactionRegion,
    transform: ViewportToImageTransform
): { x: number; y: number; width: number; height: number } | null {
    const left = transform.offsetX + region.x * transform.scaleX;
    const top = transform.offsetY + region.y * transform.scaleY;
    const right = left + region.width * transform.scaleX;
    const bottom = top + region.height * transform.scaleY;
    const b = transform.bounds;
    const x = Math.max(left, b.x);
    const y = Math.max(top, b.y);
    const x2 = Math.min(right, b.x + b.width);
    const y2 = Math.min(bottom, b.y + b.height);
    const width = Math.round(x2 - x);
    const height = Math.round(y2 - y);
    if (width < 1 || height < 1) return null;
    return { x: Math.round(x), y: Math.round(y), width, height };
}

/** Where the viewport lands inside a COMPOSED canvas (background + padding). */
export interface ComposedWindowPlacement {
    offsetX: number;
    offsetY: number;
    scaleX: number;
    scaleY: number;
    canvasWidth: number;
    canvasHeight: number;
}

/**
 * Affine map from viewport coords into a composed canvas — drives the
 * region-redaction overlay, which draws on top of the preview. Mirrors the
 * placement math of composeCapture for both capture flavors. Pure — tested.
 */
export function computeComposedWindowPlacement(params: {
    imageWidth: number;
    imageHeight: number;
    native: boolean;
    windowRect: { x: number; y: number; width: number; height: number } | null;
    scaleFactor: number;
    viewportWidth: number;
    viewportHeight: number;
    padding: number;
    cornerRadius: number;
    outputScale?: number;
}): ComposedWindowPlacement {
    const vw = Math.max(1, params.viewportWidth);
    const vh = Math.max(1, params.viewportHeight);
    if (params.native && params.windowRect) {
        const layout = computeNativeComposeLayout({
            imageWidth: params.imageWidth,
            imageHeight: params.imageHeight,
            windowRect: params.windowRect,
            scaleFactor: params.scaleFactor,
            padding: params.padding,
            outputScale: params.outputScale,
        });
        return {
            offsetX: layout.windowX,
            offsetY: layout.windowY,
            scaleX: layout.windowWidth / vw,
            scaleY: layout.windowHeight / vh,
            canvasWidth: layout.canvasWidth,
            canvasHeight: layout.canvasHeight,
        };
    }
    const layout = computeComposeLayout({
        imageWidth: params.imageWidth,
        imageHeight: params.imageHeight,
        scaleFactor: params.scaleFactor,
        padding: params.padding,
        cornerRadius: params.cornerRadius,
        outputScale: params.outputScale,
    });
    return {
        offsetX: layout.windowX,
        offsetY: layout.windowY,
        scaleX: layout.windowWidth / vw,
        scaleY: layout.windowHeight / vh,
        canvasWidth: layout.canvasWidth,
        canvasHeight: layout.canvasHeight,
    };
}

/** Mosaic cell size in logical px — chunky enough to be unrecoverable. */
const REDACTION_BLOCK_LOGICAL_PX = 9;

/**
 * Downscale a region into a small offscreen canvas, then draw it back over
 * itself clipped to a rounded rect. With smoothing OFF on the way back this
 * is a classic mosaic; with smoothing ON it reads as a heavy frosted blur —
 * both destroy the text irrecoverably and neither has the edge-bleed
 * artifacts of ctx.filter's gaussian at region borders.
 */
function downsampleRegion(
    ctx: CanvasRenderingContext2D,
    source: HTMLCanvasElement,
    rect: { x: number; y: number; width: number; height: number },
    cell: number,
    smooth: boolean
): void {
    const cols = Math.max(1, Math.round(rect.width / cell));
    const rows = Math.max(1, Math.round(rect.height / cell));
    const small = document.createElement('canvas');
    small.width = cols;
    small.height = rows;
    const smallCtx = small.getContext('2d');
    if (!smallCtx) return;
    smallCtx.imageSmoothingEnabled = true;
    smallCtx.imageSmoothingQuality = 'high';
    smallCtx.drawImage(source, rect.x, rect.y, rect.width, rect.height, 0, 0, cols, rows);
    ctx.save();
    roundedRectPath(ctx, rect.x, rect.y, rect.width, rect.height, Math.min(cell, 6));
    ctx.clip();
    ctx.imageSmoothingEnabled = smooth;
    if (smooth) ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(small, 0, 0, cols, rows, rect.x, rect.y, rect.width, rect.height);
    ctx.restore();
    ctx.imageSmoothingEnabled = true;
}

/** Default color for the solid redaction bar (classic near-black). */
export const DEFAULT_SOLID_REDACTION_COLOR = '#101114';

function fillRegion(ctx: CanvasRenderingContext2D, rect: { x: number; y: number; width: number; height: number }, radius: number, color: string): void {
    ctx.save();
    roundedRectPath(ctx, rect.x, rect.y, rect.width, rect.height, radius);
    ctx.clip();
    ctx.fillStyle = color;
    ctx.fillRect(rect.x, rect.y, rect.width, rect.height);
    ctx.restore();
}

/**
 * Bake pixelation over the given viewport regions into the window bitmap.
 * Returns a new RawCapture whose image is a canvas copy — the original stays
 * untouched so toggling regions off never needs a retake. Regions are clamped
 * to the window body, so native captures' baked shadow alpha is never touched.
 */
export function bakeRegionRedactions(raw: RawCapture, regions: readonly RedactionRegion[]): RawCapture {
    if (regions.length === 0) return raw;
    const { width, height } = captureBitmapSize(raw.image);
    if (width < 1 || height < 1 || raw.viewportWidth < 1 || raw.viewportHeight < 1) return raw;
    const canvas = document.createElement('canvas');
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext('2d');
    if (!ctx) return raw;
    ctx.drawImage(raw.image, 0, 0);
    const transform = computeViewportToImageTransform({
        native: raw.native,
        windowRect: raw.windowRect,
        imageWidth: width,
        imageHeight: height,
        viewportWidth: raw.viewportWidth,
        viewportHeight: raw.viewportHeight,
    });
    const block = Math.max(4, Math.round(REDACTION_BLOCK_LOGICAL_PX * transform.scaleX));
    for (const region of regions) {
        const mapped = mapViewportRectToImage(region, transform);
        if (!mapped) continue;
        const style = region.style ?? DEFAULT_REDACTION_STYLE;
        if (style === 'solid') {
            fillRegion(ctx, mapped, Math.min(block, 6), region.color || DEFAULT_SOLID_REDACTION_COLOR);
        } else {
            // blur = same downsample with smooth reconstruction (frosted look).
            downsampleRegion(ctx, canvas, mapped, block, style === 'blur');
        }
    }
    return { ...raw, image: canvas };
}

/**
 * Paint the selected background onto a composition canvas. 'transparent'
 * (or a missing wallpaper/preset image) leaves the field empty — the export
 * is a PNG with real alpha.
 */
function drawCaptureBackground(
    ctx: CanvasRenderingContext2D,
    canvas: HTMLCanvasElement,
    background: CaptureBackground,
    backgroundImage: HTMLImageElement | null | undefined
): void {
    if (background.kind === 'solid') {
        ctx.fillStyle = background.color;
        ctx.fillRect(0, 0, canvas.width, canvas.height);
    } else if ((background.kind === 'wallpaper' || background.kind === 'preset') && backgroundImage) {
        const cover = computeCoverRect(backgroundImage.naturalWidth, backgroundImage.naturalHeight, canvas.width, canvas.height);
        ctx.drawImage(backgroundImage, cover.x, cover.y, cover.width, cover.height);
    }
}

function roundedRectPath(ctx: CanvasRenderingContext2D, x: number, y: number, width: number, height: number, radius: number): void {
    const r = Math.max(0, Math.min(radius, width / 2, height / 2));
    ctx.beginPath();
    ctx.moveTo(x + r, y);
    ctx.arcTo(x + width, y, x + width, y + height, r);
    ctx.arcTo(x + width, y + height, x, y + height, r);
    ctx.arcTo(x, y + height, x, y, r);
    ctx.arcTo(x, y, x + width, y, r);
    ctx.closePath();
}

/**
 * Composite a raw window capture onto its background. Returns a canvas sized
 * in device pixels; encode with `canvasToPngDataUrl` for export.
 *
 * `backgroundImage` must be supplied when `background.kind` is 'preset' or
 * 'wallpaper' (the caller loads it — this function stays synchronous and
 * testable).
 */
export function composeCapture(
    raw: RawCapture,
    options: CaptureOptions,
    context: {
        cornerRadius: number;
        backgroundImage?: HTMLImageElement | null;
        outputScale?: number;
        /**
         * Clip the window bitmap to a rounded rect. Needed on platforms whose
         * capture is square (Windows/Linux). On macOS the bitmap already has
         * a rounded alpha edge — re-clipping there multiplies two anti-alias
         * ramps and darkens the rim, so pass false.
         */
        clipCorners?: boolean;
    }
): HTMLCanvasElement {
    // Native (macOS WindowServer) captures carry the real shadow and edge in
    // their alpha — composition is just background + placement. The shadow
    // toggle crops to the opaque window body instead of re-capturing.
    const bitmapSize = captureBitmapSize(raw.image);
    if (raw.native && raw.windowRect) {
        const layout = computeNativeComposeLayout({
            imageWidth: bitmapSize.width,
            imageHeight: bitmapSize.height,
            windowRect: raw.windowRect,
            scaleFactor: raw.scaleFactor,
            padding: options.padding,
            outputScale: context.outputScale,
        });
        const canvas = document.createElement('canvas');
        canvas.width = Math.max(1, layout.canvasWidth);
        canvas.height = Math.max(1, layout.canvasHeight);
        const ctx = canvas.getContext('2d');
        if (!ctx) throw new Error('Canvas 2D context unavailable');
        drawCaptureBackground(ctx, canvas, options.background, context.backgroundImage);
        if (options.shadow) {
            ctx.drawImage(raw.image, layout.imageX, layout.imageY, layout.imageWidth, layout.imageHeight);
        } else {
            const rect = raw.windowRect;
            ctx.drawImage(raw.image, rect.x, rect.y, rect.width, rect.height, layout.windowX, layout.windowY, layout.windowWidth, layout.windowHeight);
        }
        return canvas;
    }

    const layout = computeComposeLayout({
        imageWidth: bitmapSize.width,
        imageHeight: bitmapSize.height,
        scaleFactor: raw.scaleFactor,
        padding: options.padding,
        cornerRadius: context.cornerRadius,
        outputScale: context.outputScale,
    });

    // Pass 1 — the window itself, clipped to rounded corners, on its own
    // canvas. Drawing this bitmap (instead of a filled path) onto the main
    // canvas lets the shadow follow the exact alpha of the rounded window, so
    // there is no dark fringe peeking out at the corners on any platform.
    const windowCanvas = document.createElement('canvas');
    windowCanvas.width = Math.max(1, layout.windowWidth);
    windowCanvas.height = Math.max(1, layout.windowHeight);
    const windowCtx = windowCanvas.getContext('2d');
    if (!windowCtx) throw new Error('Canvas 2D context unavailable');
    if (context.clipCorners !== false) {
        roundedRectPath(windowCtx, 0, 0, layout.windowWidth, layout.windowHeight, layout.cornerRadius);
        windowCtx.clip();
    }
    windowCtx.drawImage(raw.image, 0, 0, layout.windowWidth, layout.windowHeight);

    // Pass 2 — background + shadowed window.
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, layout.canvasWidth);
    canvas.height = Math.max(1, layout.canvasHeight);
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error('Canvas 2D context unavailable');

    drawCaptureBackground(ctx, canvas, options.background, context.backgroundImage);

    ctx.save();
    if (options.shadow) {
        ctx.shadowColor = 'rgba(15, 18, 26, 0.38)';
        ctx.shadowBlur = layout.shadowBlur;
        ctx.shadowOffsetY = layout.shadowOffsetY;
    }
    ctx.drawImage(windowCanvas, layout.windowX, layout.windowY);
    ctx.restore();

    return canvas;
}

export function canvasToPngDataUrl(canvas: HTMLCanvasElement): string {
    return canvas.toDataURL('image/png');
}

export async function loadWallpaperImage(): Promise<HTMLImageElement | null> {
    if (!window.windowCapture?.getWallpaper) return null;
    const result = await window.windowCapture.getWallpaper();
    if (!result.ok || !result.dataUrl) return null;
    try {
        return await decodeImage(result.dataUrl);
    } catch {
        return null;
    }
}

// ---------------------------------------------------------------------------
// Preference persistence (per-device UI preference → localStorage, matching
// e.g. `alma-show-external-threads`).
// ---------------------------------------------------------------------------

export function loadCapturePreferences(): CaptureOptions {
    try {
        const raw = localStorage.getItem(PREFS_STORAGE_KEY);
        if (!raw) return { ...DEFAULT_CAPTURE_OPTIONS };
        const parsed = JSON.parse(raw) as Partial<CaptureOptions>;
        return normalizeCaptureOptions(parsed);
    } catch {
        return { ...DEFAULT_CAPTURE_OPTIONS };
    }
}

export function saveCapturePreferences(options: CaptureOptions): void {
    try {
        localStorage.setItem(PREFS_STORAGE_KEY, JSON.stringify(options));
    } catch {
        /* private-mode / quota errors are non-fatal */
    }
}

/** Clamp/validate anything that claims to be CaptureOptions (storage, HTTP). */
export function normalizeCaptureOptions(input: Partial<CaptureOptions> | null | undefined): CaptureOptions {
    const base = { ...DEFAULT_CAPTURE_OPTIONS };
    if (!input || typeof input !== 'object') return base;
    if (typeof input.redact === 'boolean') base.redact = input.redact;
    if (typeof input.shadow === 'boolean') base.shadow = input.shadow;
    if (typeof input.padding === 'number' && Number.isFinite(input.padding)) {
        base.padding = Math.min(CAPTURE_MAX_PADDING, Math.max(CAPTURE_MIN_PADDING, Math.round(input.padding)));
    }
    const bg = input.background;
    if (bg && typeof bg === 'object') {
        if (bg.kind === 'transparent' || bg.kind === 'wallpaper') {
            base.background = { kind: bg.kind };
        } else if (bg.kind === 'preset' && isCapturePresetId((bg as { id?: unknown }).id)) {
            base.background = { kind: 'preset', id: (bg as { id: string }).id };
        } else if (bg.kind === 'solid' && typeof (bg as { color?: unknown }).color === 'string') {
            base.background = { kind: 'solid', color: (bg as { color: string }).color };
        }
    }
    return base;
}

/**
 * Map the headless-request `background` string (from HTTP/CLI) onto a
 * CaptureBackground: 'transparent' | 'wallpaper' | a bundled preset id
 * ('paper', 'sand', …) | any CSS color string.
 */
export function backgroundFromHeadlessString(value: unknown): CaptureBackground | null {
    if (typeof value !== 'string' || value.length === 0) return null;
    if (value === 'transparent') return { kind: 'transparent' };
    if (value === 'wallpaper') return { kind: 'wallpaper' };
    if (isCapturePresetId(value)) return { kind: 'preset', id: value };
    return { kind: 'solid', color: value };
}
