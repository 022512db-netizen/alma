/**
 * Window Capture — renderer half of the "screenshot Alma beautifully" feature.
 *
 * The pipeline is entirely permission-free because we only ever capture our
 * own BrowserWindow:
 *
 *   1. redact  — toggle CSS classes on <html> so sidebar thread titles render
 *                as skeleton bars (DOM-level redaction: pixel-perfect, no OCR,
 *                nothing to leak) and capture-time UI (the capture dialog
 *                itself, toasts) hides for the frame.
 *   2. capture — main process runs webContents.capturePage() and hands back a
 *                PNG data URL at device pixels.
 *   3. compose — canvas: background (flat color / custom wallpaper /
 *                transparent) + padding + rounded corners + window shadow.
 *
 * Kept UI-free so both the dialog and the headless (HTTP/CLI) bridge share
 * the exact same code path.
 */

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

export interface RawCapture {
    image: HTMLImageElement;
    /** Display scale factor of the captured bitmap (device px per logical px). */
    scaleFactor: number;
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
 * window content already carries a 26px rounded alpha edge (transparent
 * window, Layout.tsx paints rounded-[26px]); clipping at the same radius
 * re-crisps the anti-aliased edge against the new background. On
 * Windows/Linux the bitmap is square, so this *creates* the rounded look.
 */
export function captureCornerRadius(isMac: boolean): number {
    return isMac ? 26 : 12;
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
        const result = await withTimeout(window.windowCapture.capturePage(), RAW_CAPTURE_TIMEOUT_MS, 'Window capture timed out');
        if (!result.ok || !result.dataUrl) {
            throw new Error(result.error || 'Window capture failed');
        }
        const image = await decodeImage(result.dataUrl);
        return { image, scaleFactor: result.scaleFactor && result.scaleFactor > 0 ? result.scaleFactor : 1 };
    } finally {
        root.classList.remove(CAPTURING_CLASS);
        root.classList.remove(REDACT_CLASS);
        captureInFlight = false;
    }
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
    const layout = computeComposeLayout({
        imageWidth: raw.image.naturalWidth,
        imageHeight: raw.image.naturalHeight,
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

    const bg = options.background;
    if (bg.kind === 'solid') {
        ctx.fillStyle = bg.color;
        ctx.fillRect(0, 0, canvas.width, canvas.height);
    } else if ((bg.kind === 'wallpaper' || bg.kind === 'preset') && context.backgroundImage) {
        const cover = computeCoverRect(context.backgroundImage.naturalWidth, context.backgroundImage.naturalHeight, canvas.width, canvas.height);
        ctx.drawImage(context.backgroundImage, cover.x, cover.y, cover.width, cover.height);
    }
    // 'transparent' (or a missing wallpaper/preset image) leaves the field
    // empty — the export is a PNG with real alpha.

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
