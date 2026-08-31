import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react';
import { createPortal } from 'react-dom';
import { toast } from 'sonner';
import { HexColorInput, HexColorPicker } from 'react-colorful';
import {
    Camera,
    Copy,
    Droplet,
    Grid3x3,
    Hand,
    ImagePlus,
    Maximize,
    PenLine,
    Pipette,
    Redo2,
    ScanSearch,
    RefreshCw,
    Save,
    Square,
    SquareDashed,
    Undo2,
    X,
    ZoomIn,
    ZoomOut,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Slider } from '@/components/ui/slider';
import { Switch } from '@/components/ui/switch';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import {
    CAPTURE_MAX_PADDING,
    CAPTURE_MIN_PADDING,
    DEFAULT_CAPTURE_OPTIONS,
    DEFAULT_CAPTURE_SOLID_COLOR,
    backgroundFromHeadlessString,
    bakeRegionRedactions,
    canvasToPngDataUrl,
    captureBitmapSize,
    captureCornerRadius,
    captureWindowRaw,
    composeCapture,
    computeComposedWindowPlacement,
    loadCapturePreferences,
    loadWallpaperImage,
    normalizeCaptureOptions,
    saveCapturePreferences,
    type CaptureBackground,
    type CaptureOptions,
    DEFAULT_REDACTION_STYLE,
    DEFAULT_SOLID_REDACTION_COLOR,
    type RawCapture,
    type RedactionRegion,
    type RedactionStyle,
} from '@/lib/windowCapture';
import { CAPTURE_COLOR_BACKGROUNDS, CAPTURE_PHOTO_BACKGROUNDS, loadPresetBackgroundImage } from '@/lib/captureBackgrounds';

/**
 * Window Capture host — mounted once in the main window (App.tsx). Owns:
 *   - the "open-window-capture" more-menu action → interactive dialog
 *   - the headless bridge for `POST /api/window-capture` / `alma capture`
 *
 * The dialog itself carries `data-capture-hide`, so a retake never shows the
 * capture UI inside its own screenshot (the CSS in index.css hides it for
 * the captured frame).
 */

const PREVIEW_MAX_EDGE = 1280;

/** Zoom bounds for the preview editor (1 = fit-to-frame). */
const MIN_ZOOM = 0.4;
const MAX_ZOOM = 6;
/** Smallest draggable redaction, in logical viewport px — filters out slips. */
const MIN_REGION_EDGE = 6;

type EditorMode = 'pan' | 'redact';
/** 'auto': click what was detected. 'draw': drag your own, detected or not. */
type RedactSource = 'auto' | 'draw';

type DragState = { kind: 'pan'; startX: number; startY: number; panX: number; panY: number } | { kind: 'draft'; startX: number; startY: number };

/** One undoable state of the region editor. Snapshots are immutable. */
interface RegionSnapshot {
    /** Free-drawn redactions, in viewport coords (each carries its style). */
    custom: RedactionRegion[];
    /** Auto-detected candidates the user clicked to redact → style + color. */
    picked: ReadonlyMap<string, { style: RedactionStyle; color?: string }>;
}

const EMPTY_SNAPSHOT: RegionSnapshot = { custom: [], picked: new Map() };
const MAX_HISTORY = 100;

function clampZoom(zoom: number): number {
    return Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, zoom));
}

function normalizedRect(x1: number, y1: number, x2: number, y2: number): RedactionRegion {
    return { x: Math.min(x1, x2), y: Math.min(y1, y2), width: Math.abs(x2 - x1), height: Math.abs(y2 - y1) };
}

/** Checkerboard shown behind transparent previews. */
const CHECKER_STYLE: CSSProperties = {
    backgroundImage:
        'linear-gradient(45deg, rgba(128,128,128,0.16) 25%, transparent 25%, transparent 75%, rgba(128,128,128,0.16) 75%), ' +
        'linear-gradient(45deg, rgba(128,128,128,0.16) 25%, transparent 25%, transparent 75%, rgba(128,128,128,0.16) 75%)',
    backgroundSize: '16px 16px',
    backgroundPosition: '0 0, 8px 8px',
};

function backgroundsEqual(a: CaptureBackground, b: CaptureBackground): boolean {
    if (a.kind !== b.kind) return false;
    if (a.kind === 'solid' && b.kind === 'solid') return a.color === b.color;
    if (a.kind === 'preset' && b.kind === 'preset') return a.id === b.id;
    return true;
}

/**
 * The image a background needs for composition, if any. Presets come from
 * the bundled assets; 'wallpaper' prefers the already-decoded custom image
 * and falls back to reading the managed file.
 */
async function resolveBackgroundImage(background: CaptureBackground, customWallpaper: HTMLImageElement | null): Promise<HTMLImageElement | null> {
    if (background.kind === 'preset') return loadPresetBackgroundImage(background.id);
    if (background.kind === 'wallpaper') return customWallpaper ?? (await loadWallpaperImage());
    return null;
}

export function WindowCaptureHost() {
    const { t } = useI18n();
    const { isMac } = usePlatformContext();
    const cornerRadius = captureCornerRadius(isMac);

    const [open, setOpen] = useState(false);
    const [raw, setRaw] = useState<RawCapture | null>(null);
    const [options, setOptions] = useState<CaptureOptions>(() => loadCapturePreferences());
    const [wallpaper, setWallpaper] = useState<HTMLImageElement | null>(null);
    /** Decoded image for the currently selected background (preset/wallpaper). */
    const [bgImage, setBgImage] = useState<HTMLImageElement | null>(null);
    const [isCapturing, setIsCapturing] = useState(false);
    const [isExporting, setIsExporting] = useState(false);
    const [lastSolidColor, setLastSolidColor] = useState<string>(() => {
        const prefs = loadCapturePreferences();
        return prefs.background.kind === 'solid' ? prefs.background.color : DEFAULT_CAPTURE_SOLID_COLOR;
    });
    const previewCanvasRef = useRef<HTMLCanvasElement | null>(null);
    // Latest options for the headless bridge without re-subscribing the IPC
    // listener on every change.
    const optionsRef = useRef(options);
    optionsRef.current = options;

    // --- Region-redaction editor state -----------------------------------
    const [mode, setMode] = useState<EditorMode>('pan');
    /**
     * Which of the two ways of redacting is live. They cannot both be, because
     * they want the same pointer: a detected block is a click target covering
     * its whole area, so a drag beginning inside one was swallowed by it and
     * masking PART of a detected region was impossible. The switch decides who
     * gets the pointer instead of leaving them to fight over it.
     */
    const [redactSource, setRedactSource] = useState<RedactSource>('auto');
    /** Style applied to regions added from now on; existing ones keep theirs. */
    const [style, setStyle] = useState<RedactionStyle>(DEFAULT_REDACTION_STYLE);
    const styleRef = useRef(style);
    styleRef.current = style;
    /** Bar color for the 'solid' style (session-scoped, like the style). */
    const [redactColor, setRedactColor] = useState<string>(DEFAULT_SOLID_REDACTION_COLOR);
    const redactColorRef = useRef(redactColor);
    redactColorRef.current = redactColor;

    /** The style+color regions added right now should carry. */
    const currentStyleInfo = useCallback(
        (): { style: RedactionStyle; color?: string } =>
            styleRef.current === 'solid' ? { style: 'solid', color: redactColorRef.current } : { style: styleRef.current },
        []
    );
    const [zoom, setZoom] = useState(1);
    const [pan, setPan] = useState({ x: 0, y: 0 });
    const [isPanning, setIsPanning] = useState(false);
    /** Region-edit history (undo/redo). The current snapshot is stack[index]. */
    const [history, setHistory] = useState<{ stack: RegionSnapshot[]; index: number }>({ stack: [EMPTY_SNAPSHOT], index: 0 });
    const regions = history.stack[history.index] ?? EMPTY_SNAPSHOT;
    const canUndo = history.index > 0;
    const canRedo = history.index < history.stack.length - 1;

    /** Apply an edit as a new history entry (dropping any redo tail). */
    const pushRegionEdit = useCallback((mutate: (previous: RegionSnapshot) => RegionSnapshot) => {
        setHistory(current => {
            const previous = current.stack[current.index] ?? EMPTY_SNAPSHOT;
            const next = mutate(previous);
            if (next === previous) return current;
            const stack = [...current.stack.slice(0, current.index + 1), next];
            const overflow = Math.max(0, stack.length - MAX_HISTORY);
            return { stack: stack.slice(overflow), index: stack.length - 1 - overflow };
        });
    }, []);

    const undoRegionEdit = useCallback(() => {
        setHistory(current => (current.index > 0 ? { ...current, index: current.index - 1 } : current));
    }, []);

    const redoRegionEdit = useCallback(() => {
        setHistory(current => (current.index < current.stack.length - 1 ? { ...current, index: current.index + 1 } : current));
    }, []);
    /** In-progress rubber-band rect while drawing, in viewport coords. */
    const [draft, setDraft] = useState<RedactionRegion | null>(null);
    const [frameSize, setFrameSize] = useState({ width: 0, height: 0 });
    const frameRef = useRef<HTMLDivElement | null>(null);
    const dragRef = useRef<DragState | null>(null);
    // Live mirrors for native-event handlers (wheel) and drag math.
    const panRef = useRef(pan);
    panRef.current = pan;
    const zoomRef = useRef(zoom);
    zoomRef.current = zoom;
    const draftRef = useRef(draft);
    draftRef.current = draft;

    /** Preview output scale + viewport→composed-canvas placement. */
    const previewGeometry = useMemo(() => {
        if (!raw) return null;
        const size = captureBitmapSize(raw.image);
        const longEdge = Math.max(size.width, size.height);
        const outputScale = Math.min(1, PREVIEW_MAX_EDGE / Math.max(1, longEdge));
        const placement = computeComposedWindowPlacement({
            imageWidth: size.width,
            imageHeight: size.height,
            native: raw.native,
            windowRect: raw.windowRect,
            scaleFactor: raw.scaleFactor,
            viewportWidth: raw.viewportWidth,
            viewportHeight: raw.viewportHeight,
            padding: options.padding,
            cornerRadius,
            outputScale,
        });
        return { outputScale, placement };
    }, [raw, options.padding, cornerRadius]);

    /** CSS px per composed-canvas device px at zoom 1 (fit-to-frame). */
    const fit =
        previewGeometry && frameSize.width > 0 && frameSize.height > 0
            ? Math.min(frameSize.width / previewGeometry.placement.canvasWidth, frameSize.height / previewGeometry.placement.canvasHeight)
            : 1;
    const fitRef = useRef(fit);
    fitRef.current = fit;
    const displayWidth = previewGeometry ? previewGeometry.placement.canvasWidth * fit : 0;
    const displayHeight = previewGeometry ? previewGeometry.placement.canvasHeight * fit : 0;

    const pickedCandidates = useMemo(
        () => (raw ? raw.candidates.filter(c => regions.picked.has(c.key)).map(c => ({ ...c, ...regions.picked.get(c.key) })) : []),
        [raw, regions.picked]
    );
    const activeRegions = useMemo<RedactionRegion[]>(() => [...pickedCandidates, ...regions.custom], [pickedCandidates, regions.custom]);
    /** The capture with pixelation baked in — feeds preview AND export. */
    const redactedRaw = useMemo(() => (raw && activeRegions.length > 0 ? bakeRegionRedactions(raw, activeRegions) : raw), [raw, activeRegions]);

    /** Viewport-region → frame CSS rect (through compose placement, fit, view). */
    const regionToCss = useCallback(
        (region: RedactionRegion) => {
            if (!previewGeometry) return { left: 0, top: 0, width: 0, height: 0 };
            const p = previewGeometry.placement;
            const k = fit * zoom;
            return {
                left: pan.x + (p.offsetX + region.x * p.scaleX) * k,
                top: pan.y + (p.offsetY + region.y * p.scaleY) * k,
                width: region.width * p.scaleX * k,
                height: region.height * p.scaleY * k,
            };
        },
        [previewGeometry, fit, zoom, pan]
    );

    /** Frame client point → viewport coords, clamped to the window. */
    const clientToViewport = useCallback(
        (clientX: number, clientY: number): { x: number; y: number } | null => {
            const frame = frameRef.current;
            if (!frame || !previewGeometry || !raw) return null;
            const rect = frame.getBoundingClientRect();
            const p = previewGeometry.placement;
            const k = fitRef.current * zoomRef.current;
            const vx = (clientX - rect.left - panRef.current.x - p.offsetX * k) / (p.scaleX * k);
            const vy = (clientY - rect.top - panRef.current.y - p.offsetY * k) / (p.scaleY * k);
            return { x: Math.min(raw.viewportWidth, Math.max(0, vx)), y: Math.min(raw.viewportHeight, Math.max(0, vy)) };
        },
        [previewGeometry, raw]
    );

    const resetView = useCallback(() => {
        setZoom(1);
        setPan({
            x: (frameSize.width - displayWidth) / 2,
            y: (frameSize.height - displayHeight) / 2,
        });
    }, [frameSize.width, frameSize.height, displayWidth, displayHeight]);

    /** Zoom keeping the given frame point stationary. */
    const zoomAt = useCallback((cx: number, cy: number, nextZoom: number) => {
        const prev = zoomRef.current;
        const next = clampZoom(nextZoom);
        if (next === prev) return;
        const p = panRef.current;
        setPan({ x: cx - ((cx - p.x) / prev) * next, y: cy - ((cy - p.y) / prev) * next });
        setZoom(next);
    }, []);

    const zoomBy = useCallback(
        (factor: number) => {
            zoomAt(frameSize.width / 2, frameSize.height / 2, zoomRef.current * factor);
        },
        [zoomAt, frameSize.width, frameSize.height]
    );

    // Track the preview frame's size (it depends on the dialog's viewport).
    useEffect(() => {
        if (!open) return;
        const frame = frameRef.current;
        if (!frame) return;
        const observer = new ResizeObserver(entries => {
            const rect = entries[0]?.contentRect;
            if (rect) setFrameSize({ width: rect.width, height: rect.height });
        });
        observer.observe(frame);
        return () => observer.disconnect();
    }, [open]);

    // Re-fit whenever the composed size or the frame changes (padding slider,
    // window resize) — the view always starts centered at fit scale.
    useEffect(() => {
        if (displayWidth <= 0 || displayHeight <= 0) return;
        resetView();
    }, [displayWidth, displayHeight, resetView]);

    // …and whenever a NEW shot lands. A retake of the same window produces an
    // identical composed size, so the effect above doesn't re-run and the
    // previous session's pan/zoom leaked into the fresh capture (user report:
    // "拖走之后下次拍照还是这个位置").
    useEffect(() => {
        if (!raw) return;
        resetView();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [raw]);

    // Wheel zoom toward the cursor. Native listener: React attaches wheel
    // handlers passively at the root, so preventDefault would be ignored.
    useEffect(() => {
        if (!open) return;
        const frame = frameRef.current;
        if (!frame) return;
        const onWheel = (event: WheelEvent) => {
            event.preventDefault();
            const rect = frame.getBoundingClientRect();
            zoomAt(event.clientX - rect.left, event.clientY - rect.top, zoomRef.current * Math.exp(-event.deltaY * 0.0016));
        };
        frame.addEventListener('wheel', onWheel, { passive: false });
        return () => frame.removeEventListener('wheel', onWheel);
    }, [open, zoomAt]);

    const handleFramePointerDown = useCallback(
        (event: React.PointerEvent<HTMLDivElement>) => {
            if (!previewGeometry) return;
            // The floating toolbar lives inside the frame — its clicks bubble
            // here and must never start a pan or a rubber band.
            if ((event.target as HTMLElement).closest?.('button')) return;
            // Capture may throw for exotic/synthetic pointers — the drag still
            // works through the React handlers, so it's best-effort only.
            const capturePointer = () => {
                try {
                    event.currentTarget.setPointerCapture(event.pointerId);
                } catch {
                    /* non-capturable pointer */
                }
            };
            if (event.button === 1 || (mode === 'pan' && event.button === 0)) {
                dragRef.current = { kind: 'pan', startX: event.clientX, startY: event.clientY, panX: panRef.current.x, panY: panRef.current.y };
                setIsPanning(true);
                capturePointer();
                event.preventDefault();
                return;
            }
            if (mode === 'redact' && event.button === 0) {
                // Clicks on an existing region / suggestion are handled by it.
                if ((event.target as HTMLElement).closest?.('[data-region]')) return;
                const point = clientToViewport(event.clientX, event.clientY);
                if (!point) return;
                dragRef.current = { kind: 'draft', startX: point.x, startY: point.y };
                setDraft({ x: point.x, y: point.y, width: 0, height: 0 });
                capturePointer();
                event.preventDefault();
            }
        },
        [previewGeometry, mode, clientToViewport]
    );

    const handleFramePointerMove = useCallback(
        (event: React.PointerEvent<HTMLDivElement>) => {
            const drag = dragRef.current;
            if (!drag) return;
            if (drag.kind === 'pan') {
                setPan({ x: drag.panX + event.clientX - drag.startX, y: drag.panY + event.clientY - drag.startY });
            } else {
                const point = clientToViewport(event.clientX, event.clientY);
                if (point) setDraft(normalizedRect(drag.startX, drag.startY, point.x, point.y));
            }
        },
        [clientToViewport]
    );

    const handleFramePointerUp = useCallback(() => {
        const drag = dragRef.current;
        dragRef.current = null;
        setIsPanning(false);
        if (drag?.kind === 'draft') {
            const done = draftRef.current;
            if (done && done.width >= MIN_REGION_EDGE && done.height >= MIN_REGION_EDGE) {
                const styled = { ...done, ...currentStyleInfo() };
                pushRegionEdit(previous => ({ ...previous, custom: [...previous.custom, styled] }));
            }
            setDraft(null);
        }
    }, [pushRegionEdit, currentStyleInfo]);

    const persistOptions = useCallback((next: CaptureOptions) => {
        setOptions(next);
        saveCapturePreferences(next);
    }, []);

    const takeCapture = useCallback(
        async (redact: boolean): Promise<RawCapture | null> => {
            setIsCapturing(true);
            try {
                return await captureWindowRaw({ redact });
            } catch (error) {
                console.error('[WindowCapture] capture failed:', error);
                toast.error(t('capture.failed'), { description: error instanceof Error ? error.message : undefined });
                return null;
            } finally {
                setIsCapturing(false);
            }
        },
        [t]
    );

    const openDialog = useCallback(async () => {
        if (open || isCapturing) return;
        const prefs = loadCapturePreferences();
        setOptions(prefs);
        const [shot, wallpaperImage] = await Promise.all([takeCapture(prefs.redact), loadWallpaperImage()]);
        if (!shot) return;
        setWallpaper(wallpaperImage);
        // A wallpaper preference without a stored wallpaper falls back to the
        // default background so the preview never silently shows "transparent".
        if (prefs.background.kind === 'wallpaper' && !wallpaperImage) {
            setOptions(current => ({ ...current, background: DEFAULT_CAPTURE_OPTIONS.background }));
        }
        // Region redactions are per-shot, never persisted across sessions.
        setHistory({ stack: [EMPTY_SNAPSHOT], index: 0 });
        setDraft(null);
        setMode('pan');
        setRaw(shot);
        setOpen(true);
    }, [open, isCapturing, takeCapture]);

    const retake = useCallback(
        async (redact?: boolean) => {
            const shot = await takeCapture(redact ?? optionsRef.current.redact);
            if (shot) setRaw(shot);
        },
        [takeCapture]
    );

    // Entry point: sidebar more-menu (macOS/Windows popover window or the
    // Linux in-app host — both route through the same moreMenu action IPC).
    useEffect(() => {
        if (!window.moreMenu?.onAction) return;
        return window.moreMenu.onAction(({ action }) => {
            if (action === 'open-window-capture') {
                void openDialog();
            }
        });
    }, [openDialog]);

    // Headless bridge: HTTP API / `alma capture`. Runs the same pipeline
    // without opening the dialog and answers over IPC.
    useEffect(() => {
        if (!window.windowCapture?.onCaptureRequest) return;
        return window.windowCapture.onCaptureRequest(async ({ requestId, options: requested }) => {
            try {
                // Saved preferences are the base; explicit request fields win.
                // Headless captures default to redaction ON — the CLI/agent
                // path should never leak thread titles by accident.
                const merged: Partial<CaptureOptions> = { ...loadCapturePreferences() };
                merged.redact = typeof requested.redact === 'boolean' ? requested.redact : true;
                if (typeof requested.padding === 'number') merged.padding = requested.padding;
                if (typeof requested.shadow === 'boolean') merged.shadow = requested.shadow;
                const requestedBackground = backgroundFromHeadlessString(requested.background);
                if (requestedBackground) merged.background = requestedBackground;
                const prefs = normalizeCaptureOptions(merged);
                const [shot, backgroundImage] = await Promise.all([captureWindowRaw({ redact: prefs.redact }), resolveBackgroundImage(prefs.background, null)]);
                const canvas = composeCapture(shot, prefs, { cornerRadius, backgroundImage, clipCorners: !isMac });
                await window.windowCapture.sendResult({ requestId, ok: true, dataUrl: canvasToPngDataUrl(canvas) });
            } catch (error) {
                await window.windowCapture
                    .sendResult({ requestId, ok: false, error: error instanceof Error ? error.message : 'Window capture failed' })
                    .catch(() => {});
            }
        });
    }, [cornerRadius, isMac]);

    // Resolve the background image whenever the selection changes so the
    // preview effect below can stay synchronous.
    useEffect(() => {
        if (!open) return;
        let cancelled = false;
        void resolveBackgroundImage(options.background, wallpaper).then(image => {
            if (!cancelled) setBgImage(image);
        });
        return () => {
            cancelled = true;
        };
    }, [open, options.background, wallpaper]);

    // Live preview: recompose at a bounded scale whenever the source, any
    // option, or the baked region redactions change. Full-resolution
    // composition only happens on export.
    useEffect(() => {
        if (!open || !redactedRaw || !previewGeometry) return;
        const canvas = previewCanvasRef.current;
        if (!canvas) return;
        const frame = requestAnimationFrame(() => {
            const composed = composeCapture(redactedRaw, options, {
                cornerRadius,
                backgroundImage: bgImage,
                outputScale: previewGeometry.outputScale,
                clipCorners: !isMac,
            });
            canvas.width = composed.width;
            canvas.height = composed.height;
            const ctx = canvas.getContext('2d');
            if (ctx) {
                ctx.clearRect(0, 0, canvas.width, canvas.height);
                ctx.drawImage(composed, 0, 0);
            }
        });
        return () => cancelAnimationFrame(frame);
    }, [open, redactedRaw, previewGeometry, options, bgImage, cornerRadius, isMac]);

    // Async so the export never races the bgImage effect — it resolves the
    // background itself. Exports the region-redacted bitmap (baked at full
    // resolution — the bake works on the raw capture's pixels).
    const composeFullResolution = useCallback(async (): Promise<string | null> => {
        if (!redactedRaw) return null;
        const backgroundImage = await resolveBackgroundImage(options.background, wallpaper);
        const canvas = composeCapture(redactedRaw, options, { cornerRadius, backgroundImage, clipCorners: !isMac });
        return canvasToPngDataUrl(canvas);
    }, [redactedRaw, options, wallpaper, cornerRadius, isMac]);

    const handleCopy = useCallback(async () => {
        setIsExporting(true);
        try {
            const dataUrl = await composeFullResolution();
            if (!dataUrl) return;
            const result = await window.windowCapture.copyImage(dataUrl);
            if (!result.ok) {
                toast.error(t('capture.failed'), { description: result.error });
                return;
            }
            toast.success(t('capture.copied'));
            setOpen(false);
        } finally {
            setIsExporting(false);
        }
    }, [composeFullResolution, t]);

    const handleSave = useCallback(async () => {
        setIsExporting(true);
        try {
            const dataUrl = await composeFullResolution();
            if (!dataUrl) return;
            const result = await window.windowCapture.saveImage(dataUrl);
            if (!result.ok) {
                toast.error(t('capture.failed'), { description: result.error });
                return;
            }
            if (result.canceled || !result.filePath) return;
            const filePath = result.filePath;
            toast.success(t('capture.saved'), {
                action: {
                    label: t('capture.reveal'),
                    onClick: () => void window.systemFile?.showItemInFolder(filePath),
                },
            });
            setOpen(false);
        } finally {
            setIsExporting(false);
        }
    }, [composeFullResolution, t]);

    const handleRedactToggle = useCallback(
        (redact: boolean) => {
            persistOptions({ ...optionsRef.current, redact });
            // Redaction is DOM-level, so a toggle needs fresh pixels.
            void retake(redact);
        },
        [persistOptions, retake]
    );

    const handlePickWallpaper = useCallback(async () => {
        const result = await window.windowCapture.pickWallpaper();
        if (!result.ok) {
            toast.error(t('capture.failed'), { description: result.error });
            return;
        }
        if (result.canceled || !result.dataUrl) return;
        const image = new Image();
        image.onload = () => {
            setWallpaper(image);
            persistOptions({ ...optionsRef.current, background: { kind: 'wallpaper' } });
        };
        image.src = result.dataUrl;
    }, [persistOptions, t]);

    // Escape closes; ⌘/Ctrl+C copies; ⌘/Ctrl+Z / ⇧⌘Z / Ctrl+Y undo/redo
    // region edits.
    useEffect(() => {
        if (!open) return;
        const onKeyDown = (event: KeyboardEvent) => {
            const key = event.key.toLowerCase();
            if (event.key === 'Escape') {
                // An open popover (the color pickers) claims Escape for itself —
                // fall through so Radix closes it instead of the whole dialog.
                if (document.querySelector('[data-radix-popper-content-wrapper]')) return;
                event.stopPropagation();
                setOpen(false);
            } else if ((event.metaKey || event.ctrlKey) && key === 'z') {
                event.preventDefault();
                event.stopPropagation();
                if (event.shiftKey) redoRegionEdit();
                else undoRegionEdit();
            } else if (event.ctrlKey && key === 'y') {
                event.preventDefault();
                event.stopPropagation();
                redoRegionEdit();
            } else if ((event.metaKey || event.ctrlKey) && key === 'c') {
                event.preventDefault();
                void handleCopy();
            }
        };
        window.addEventListener('keydown', onKeyDown, true);
        return () => window.removeEventListener('keydown', onKeyDown, true);
    }, [open, handleCopy, undoRegionEdit, redoRegionEdit]);

    const isTransparent = options.background.kind === 'transparent';
    const isSolid = options.background.kind === 'solid';
    // The free-form solid color survives switching to other backgrounds so
    // the swatch doesn't reset mid-session.
    const solidColor = options.background.kind === 'solid' ? options.background.color : lastSolidColor;

    if (!open) return null;

    return createPortal(
        <div data-capture-hide="" className="fixed inset-0 z-50 flex items-center justify-center">
            <div className="absolute inset-0 bg-black/30 backdrop-blur-[3px]" onClick={() => setOpen(false)} />
            <div
                role="dialog"
                aria-modal="true"
                aria-label={t('capture.title')}
                className={cn(
                    'relative z-10 w-full max-w-4xl mx-4 rounded-xl shadow-2xl overflow-hidden',
                    'bg-white text-gray-800 border border-gray-200/60',
                    'dark:bg-neutral-800 dark:text-gray-100 dark:border-neutral-700/50 dark:shadow-black/30'
                )}
            >
                <div className="flex items-center justify-between px-5 pt-4 pb-3">
                    <div className="flex items-center gap-2">
                        <Camera size={15} className="text-muted-foreground" />
                        <h3 className="text-base font-medium leading-none tracking-tight">{t('capture.title')}</h3>
                    </div>
                    <Button variant="ghost" size="icon" onClick={() => setOpen(false)} aria-label={t('common.close')}>
                        <X size={14} />
                    </Button>
                </div>

                <div className="flex gap-5 px-5 pb-4">
                    {/* Preview column — the toolbar row sits ABOVE the editor
                        frame so controls never cover the composed image. */}
                    <div className="flex-1 min-w-0 flex flex-col gap-2">
                        <div className="flex h-7 shrink-0 items-center justify-between gap-2">
                            <div className="min-w-0 truncate text-[11px] text-muted-foreground">
                                {mode === 'redact' ? t(redactSource === 'auto' ? 'capture.regionHint' : 'capture.regionHintDraw') : ''}
                            </div>
                            {/* Editor toolbar */}
                            <div className="flex shrink-0 items-center gap-0.5">
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    className={cn('rounded-full', mode === 'pan' && 'bg-muted text-foreground')}
                                    onClick={() => setMode('pan')}
                                    aria-label={t('capture.panTool')}
                                    title={t('capture.panTool')}
                                >
                                    <Hand size={12} />
                                </Button>
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    className={cn('rounded-full', mode === 'redact' && 'bg-muted text-foreground')}
                                    onClick={() => setMode('redact')}
                                    aria-label={t('capture.redactTool')}
                                    title={t('capture.redactTool')}
                                >
                                    <SquareDashed size={12} />
                                </Button>
                                {mode === 'redact' && (
                                    <>
                                        <div className="w-px h-4 bg-border/70 mx-0.5" />
                                        {/* Which way of redacting owns the pointer. */}
                                        <Button
                                            variant="ghost"
                                            size="icon-xs"
                                            className={cn('rounded-full', redactSource === 'auto' && 'bg-muted text-foreground')}
                                            onClick={() => setRedactSource('auto')}
                                            aria-label={t('capture.sourceAuto')}
                                            title={t('capture.sourceAutoHint')}
                                        >
                                            <ScanSearch size={12} />
                                        </Button>
                                        <Button
                                            variant="ghost"
                                            size="icon-xs"
                                            className={cn('rounded-full', redactSource === 'draw' && 'bg-muted text-foreground')}
                                            onClick={() => setRedactSource('draw')}
                                            aria-label={t('capture.sourceDraw')}
                                            title={t('capture.sourceDrawHint')}
                                        >
                                            <PenLine size={12} />
                                        </Button>
                                        <div className="w-px h-4 bg-border/70 mx-0.5" />
                                        <Button
                                            variant="ghost"
                                            size="icon-xs"
                                            className={cn('rounded-full', style === 'mosaic' && 'bg-muted text-foreground')}
                                            onClick={() => setStyle('mosaic')}
                                            aria-label={t('capture.styleMosaic')}
                                            title={t('capture.styleMosaic')}
                                        >
                                            <Grid3x3 size={12} />
                                        </Button>
                                        <Button
                                            variant="ghost"
                                            size="icon-xs"
                                            className={cn('rounded-full', style === 'blur' && 'bg-muted text-foreground')}
                                            onClick={() => setStyle('blur')}
                                            aria-label={t('capture.styleBlur')}
                                            title={t('capture.styleBlur')}
                                        >
                                            <Droplet size={12} />
                                        </Button>
                                        <Button
                                            variant="ghost"
                                            size="icon-xs"
                                            className={cn('rounded-full', style === 'solid' && 'bg-muted text-foreground')}
                                            onClick={() => setStyle('solid')}
                                            aria-label={t('capture.styleSolid')}
                                            title={t('capture.styleSolid')}
                                        >
                                            <Square size={12} fill={redactColor} className="text-transparent" />
                                        </Button>
                                        {style === 'solid' && (
                                            <Popover>
                                                <PopoverTrigger asChild>
                                                    <button
                                                        type="button"
                                                        aria-label={t('capture.solidColor')}
                                                        title={t('capture.solidColor')}
                                                        className="h-6 w-6 p-0 rounded-full flex items-center justify-center"
                                                    >
                                                        <span
                                                            className="h-3.5 w-3.5 rounded-full border border-black/20 dark:border-white/25"
                                                            style={{ backgroundColor: redactColor }}
                                                        />
                                                    </button>
                                                </PopoverTrigger>
                                                <PopoverContent data-capture-hide="" className="w-auto p-3" align="end">
                                                    <div className="flex flex-col gap-3">
                                                        <HexColorPicker color={redactColor} onChange={setRedactColor} />
                                                        <HexColorInput
                                                            color={redactColor}
                                                            onChange={setRedactColor}
                                                            prefixed
                                                            className="flex h-8 w-full rounded-md border border-input bg-background px-3 py-1 text-sm font-mono focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                                        />
                                                    </div>
                                                </PopoverContent>
                                            </Popover>
                                        )}
                                    </>
                                )}
                                <div className="w-px h-4 bg-border/70 mx-0.5" />
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    className="rounded-full"
                                    onClick={undoRegionEdit}
                                    disabled={!canUndo}
                                    aria-label={t('capture.undo')}
                                    title={t('capture.undo')}
                                >
                                    <Undo2 size={12} />
                                </Button>
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    className="rounded-full"
                                    onClick={redoRegionEdit}
                                    disabled={!canRedo}
                                    aria-label={t('capture.redo')}
                                    title={t('capture.redo')}
                                >
                                    <Redo2 size={12} />
                                </Button>
                                <div className="w-px h-4 bg-border/70 mx-0.5" />
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    className="rounded-full"
                                    onClick={() => zoomBy(1 / 1.25)}
                                    aria-label={t('capture.zoomOut')}
                                    title={t('capture.zoomOut')}
                                >
                                    <ZoomOut size={12} />
                                </Button>
                                <button
                                    type="button"
                                    className="h-6 min-w-10 px-1 text-[10px] tabular-nums text-muted-foreground hover:text-foreground"
                                    onClick={resetView}
                                    title={t('capture.zoomReset')}
                                >
                                    {Math.round(zoom * 100)}%
                                </button>
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    className="rounded-full"
                                    onClick={() => zoomBy(1.25)}
                                    aria-label={t('capture.zoomIn')}
                                    title={t('capture.zoomIn')}
                                >
                                    <ZoomIn size={12} />
                                </Button>
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    className="rounded-full"
                                    onClick={resetView}
                                    aria-label={t('capture.zoomReset')}
                                    title={t('capture.zoomReset')}
                                >
                                    <Maximize size={12} />
                                </Button>
                            </div>
                        </div>
                        <div
                            ref={frameRef}
                            className={cn(
                                'relative h-[50vh] rounded-lg border border-border/50 overflow-hidden select-none',
                                mode === 'pan' ? (isPanning ? 'cursor-grabbing' : 'cursor-grab') : 'cursor-crosshair'
                            )}
                            style={CHECKER_STYLE}
                            onPointerDown={handleFramePointerDown}
                            onPointerMove={handleFramePointerMove}
                            onPointerUp={handleFramePointerUp}
                            onPointerCancel={handleFramePointerUp}
                        >
                            <div
                                className="absolute left-0 top-0"
                                style={{ transform: `translate(${pan.x}px, ${pan.y}px) scale(${zoom})`, transformOrigin: '0 0' }}
                            >
                                <canvas
                                    ref={previewCanvasRef}
                                    className="block"
                                    style={{ width: displayWidth || undefined, height: displayHeight || undefined }}
                                />
                            </div>

                            {/* Region overlay — only interactive in redact mode. */}
                            {mode === 'redact' && previewGeometry && raw && (
                                <div className="absolute inset-0 overflow-hidden pointer-events-none">
                                    {/* Auto-detected suggestions (dashed; click to redact) */}
                                    {raw.candidates
                                        .filter(candidate => !regions.picked.has(candidate.key))
                                        .map(candidate => (
                                            <div
                                                key={candidate.key}
                                                data-region=""
                                                role="button"
                                                title={t('capture.regionSuggestion')}
                                                className={cn(
                                                    'absolute rounded-[3px] border border-dashed border-primary/55',
                                                    // Still drawn while drawing — they are useful
                                                    // as a guide — but they stop taking the
                                                    // pointer, which is the whole conflict.
                                                    redactSource === 'auto'
                                                        ? 'pointer-events-auto cursor-pointer hover:border-primary hover:bg-primary/10'
                                                        : 'pointer-events-none opacity-60'
                                                )}
                                                style={regionToCss(candidate)}
                                                onClick={() =>
                                                    pushRegionEdit(previous => ({
                                                        ...previous,
                                                        picked: new Map(previous.picked).set(candidate.key, currentStyleInfo()),
                                                    }))
                                                }
                                            />
                                        ))}
                                    {/* Applied: picked suggestions (click to undo) */}
                                    {pickedCandidates.map(candidate => (
                                        <div
                                            key={candidate.key}
                                            data-region=""
                                            role="button"
                                            title={t('capture.regionRemove')}
                                            className={cn(
                                                'group absolute rounded-[3px] border border-transparent',
                                                redactSource === 'auto' ? 'pointer-events-auto cursor-pointer hover:border-primary/70' : 'pointer-events-none'
                                            )}
                                            style={regionToCss(candidate)}
                                            onClick={() =>
                                                pushRegionEdit(previous => {
                                                    const picked = new Map(previous.picked);
                                                    picked.delete(candidate.key);
                                                    return { ...previous, picked };
                                                })
                                            }
                                        >
                                            <span className="absolute -top-2 -right-2 hidden group-hover:flex h-4 w-4 items-center justify-center rounded-full border border-border bg-background text-muted-foreground">
                                                <X size={9} />
                                            </span>
                                        </div>
                                    ))}
                                    {/* Applied: free-drawn regions (click to undo) */}
                                    {regions.custom.map((region, index) => (
                                        <div
                                            key={`custom-${index}`}
                                            data-region=""
                                            role="button"
                                            title={t('capture.regionRemove')}
                                            className={cn(
                                                'group absolute rounded-[3px] border border-transparent',
                                                // Same rule as the detected blocks: while drawing, the
                                                // pointer belongs to drawing. A mistake is undone with
                                                // undo, not by having to aim at the thing you just drew.
                                                redactSource === 'auto' ? 'pointer-events-auto cursor-pointer hover:border-primary/70' : 'pointer-events-none'
                                            )}
                                            style={regionToCss(region)}
                                            onClick={() => pushRegionEdit(previous => ({ ...previous, custom: previous.custom.filter((_, i) => i !== index) }))}
                                        >
                                            <span className="absolute -top-2 -right-2 hidden group-hover:flex h-4 w-4 items-center justify-center rounded-full border border-border bg-background text-muted-foreground">
                                                <X size={9} />
                                            </span>
                                        </div>
                                    ))}
                                    {/* Rubber band while drawing */}
                                    {draft && draft.width > 0 && draft.height > 0 && (
                                        <div className="absolute rounded-[3px] border border-dashed border-primary bg-primary/10" style={regionToCss(draft)} />
                                    )}
                                </div>
                            )}
                        </div>
                    </div>

                    {/* Controls */}
                    <div className="w-56 shrink-0 flex flex-col gap-5 py-1">
                        <div>
                            <div className="text-xs font-medium text-muted-foreground mb-2">{t('capture.background')}</div>
                            <div className="grid grid-cols-5 gap-2">
                                {/* Row 1: real photographs. Row 2: soft color
                                    fields — the "preset colors". */}
                                {[...CAPTURE_PHOTO_BACKGROUNDS, ...CAPTURE_COLOR_BACKGROUNDS].map(preset => {
                                    const value: CaptureBackground = { kind: 'preset', id: preset.id };
                                    return (
                                        <button
                                            key={preset.id}
                                            type="button"
                                            aria-label={preset.id}
                                            title={preset.id}
                                            className={cn(
                                                'w-7 h-7 rounded-full border border-black/10 dark:border-white/15 overflow-hidden bg-cover bg-center',
                                                backgroundsEqual(options.background, value) && 'ring-2 ring-primary ring-offset-2 ring-offset-background'
                                            )}
                                            style={{ backgroundImage: `url(${preset.url})` }}
                                            onClick={() => persistOptions({ ...options, background: value })}
                                        />
                                    );
                                })}
                                {/* Free-form solid color */}
                                <Popover>
                                    <PopoverTrigger asChild>
                                        <button
                                            type="button"
                                            aria-label={t('capture.customColor')}
                                            title={t('capture.customColor')}
                                            className={cn(
                                                'w-7 h-7 rounded-full border border-black/10 dark:border-white/15 flex items-center justify-center',
                                                isSolid && 'ring-2 ring-primary ring-offset-2 ring-offset-background'
                                            )}
                                            style={{ backgroundColor: solidColor }}
                                            onClick={() => persistOptions({ ...options, background: { kind: 'solid', color: solidColor } })}
                                        >
                                            {!isSolid && <Pipette size={11} className="text-white/80 mix-blend-difference" />}
                                        </button>
                                    </PopoverTrigger>
                                    <PopoverContent data-capture-hide="" className="w-auto p-3" align="end">
                                        <div className="flex flex-col gap-3">
                                            <HexColorPicker
                                                color={solidColor}
                                                onChange={color => {
                                                    setLastSolidColor(color);
                                                    persistOptions({ ...optionsRef.current, background: { kind: 'solid', color } });
                                                }}
                                            />
                                            <HexColorInput
                                                color={solidColor}
                                                onChange={color => {
                                                    setLastSolidColor(color);
                                                    persistOptions({ ...optionsRef.current, background: { kind: 'solid', color } });
                                                }}
                                                prefixed
                                                className="flex h-8 w-full rounded-md border border-input bg-background px-3 py-1 text-sm font-mono focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                                            />
                                        </div>
                                    </PopoverContent>
                                </Popover>
                                {/* Transparent */}
                                <button
                                    type="button"
                                    aria-label={t('capture.transparent')}
                                    title={t('capture.transparent')}
                                    className={cn(
                                        'w-7 h-7 rounded-full border border-black/10 dark:border-white/15 overflow-hidden',
                                        isTransparent && 'ring-2 ring-primary ring-offset-2 ring-offset-background'
                                    )}
                                    style={CHECKER_STYLE}
                                    onClick={() => persistOptions({ ...options, background: { kind: 'transparent' } })}
                                />
                                {/* Custom wallpaper */}
                                <button
                                    type="button"
                                    aria-label={t('capture.customImage')}
                                    title={t('capture.customImage')}
                                    className={cn(
                                        'w-7 h-7 rounded-full border border-dashed border-muted-foreground/40 flex items-center justify-center overflow-hidden text-muted-foreground hover:text-foreground',
                                        options.background.kind === 'wallpaper' && 'ring-2 ring-primary ring-offset-2 ring-offset-background border-solid'
                                    )}
                                    onClick={() => {
                                        if (wallpaper) {
                                            persistOptions({ ...options, background: { kind: 'wallpaper' } });
                                        } else {
                                            void handlePickWallpaper();
                                        }
                                    }}
                                    onDoubleClick={() => void handlePickWallpaper()}
                                >
                                    {wallpaper ? <img src={wallpaper.src} alt="" className="w-full h-full object-cover" /> : <ImagePlus size={13} />}
                                </button>
                            </div>
                            {wallpaper && options.background.kind === 'wallpaper' && (
                                <button
                                    type="button"
                                    className="mt-2 text-[11px] text-muted-foreground hover:text-foreground underline underline-offset-2"
                                    onClick={() => void handlePickWallpaper()}
                                >
                                    {t('capture.changeImage')}
                                </button>
                            )}
                        </div>

                        <div>
                            <div className="flex items-center justify-between mb-2">
                                <span className="text-xs font-medium text-muted-foreground">{t('capture.padding')}</span>
                                <span className="text-[11px] tabular-nums text-muted-foreground/70">{options.padding}px</span>
                            </div>
                            <Slider
                                value={[options.padding]}
                                min={CAPTURE_MIN_PADDING}
                                max={CAPTURE_MAX_PADDING}
                                step={4}
                                onValueChange={([padding]) => setOptions(current => ({ ...current, padding }))}
                                onValueCommit={([padding]) => persistOptions({ ...optionsRef.current, padding })}
                            />
                        </div>

                        <div className="flex items-center justify-between">
                            <span className="text-xs font-medium text-muted-foreground">{t('capture.shadow')}</span>
                            <Switch checked={options.shadow} onCheckedChange={shadow => persistOptions({ ...options, shadow })} />
                        </div>

                        <div className="flex items-center justify-between">
                            <div className="min-w-0 pr-2">
                                <div className="text-xs font-medium text-muted-foreground">{t('capture.privacy')}</div>
                                <div className="text-[11px] text-muted-foreground/60 leading-snug mt-0.5">{t('capture.privacyHint')}</div>
                            </div>
                            <Switch checked={options.redact} onCheckedChange={handleRedactToggle} disabled={isCapturing} />
                        </div>
                    </div>
                </div>

                <div className="flex items-center gap-2 px-5 pb-4 pt-1">
                    <Button variant="ghost" size="sm" className="gap-1.5" onClick={() => void retake()} disabled={isCapturing}>
                        <RefreshCw size={13} className={cn(isCapturing && 'animate-spin')} />
                        {t('capture.retake')}
                    </Button>
                    <div className="flex-1" />
                    <Button variant="outline" size="sm" className="gap-1.5" onClick={() => void handleSave()} disabled={isExporting || !raw}>
                        <Save size={13} />
                        {t('capture.save')}
                    </Button>
                    <Button size="sm" className="gap-1.5" onClick={() => void handleCopy()} disabled={isExporting || !raw}>
                        <Copy size={13} />
                        {t('capture.copy')}
                    </Button>
                </div>
            </div>
        </div>,
        document.body
    );
}
