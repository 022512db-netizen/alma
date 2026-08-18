import { useCallback, useEffect, useRef, useState, type CSSProperties } from 'react';
import { createPortal } from 'react-dom';
import { toast } from 'sonner';
import { HexColorInput, HexColorPicker } from 'react-colorful';
import { Camera, Copy, ImagePlus, Pipette, RefreshCw, Save, X } from 'lucide-react';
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
    canvasToPngDataUrl,
    captureCornerRadius,
    captureWindowRaw,
    composeCapture,
    loadCapturePreferences,
    loadWallpaperImage,
    normalizeCaptureOptions,
    saveCapturePreferences,
    type CaptureBackground,
    type CaptureOptions,
    type RawCapture,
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

    // Live preview: recompose at a bounded scale whenever the source or any
    // option changes. Full-resolution composition only happens on export.
    useEffect(() => {
        if (!open || !raw) return;
        const canvas = previewCanvasRef.current;
        if (!canvas) return;
        const frame = requestAnimationFrame(() => {
            const longEdge = Math.max(raw.image.naturalWidth, raw.image.naturalHeight);
            const outputScale = Math.min(1, PREVIEW_MAX_EDGE / Math.max(1, longEdge));
            const composed = composeCapture(raw, options, { cornerRadius, backgroundImage: bgImage, outputScale, clipCorners: !isMac });
            canvas.width = composed.width;
            canvas.height = composed.height;
            const ctx = canvas.getContext('2d');
            if (ctx) {
                ctx.clearRect(0, 0, canvas.width, canvas.height);
                ctx.drawImage(composed, 0, 0);
            }
        });
        return () => cancelAnimationFrame(frame);
    }, [open, raw, options, bgImage, cornerRadius, isMac]);

    // Async so the export never races the bgImage effect — it resolves the
    // background itself.
    const composeFullResolution = useCallback(async (): Promise<string | null> => {
        if (!raw) return null;
        const backgroundImage = await resolveBackgroundImage(options.background, wallpaper);
        const canvas = composeCapture(raw, options, { cornerRadius, backgroundImage, clipCorners: !isMac });
        return canvasToPngDataUrl(canvas);
    }, [raw, options, wallpaper, cornerRadius, isMac]);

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

    // Escape closes; ⌘/Ctrl+C copies the composed result.
    useEffect(() => {
        if (!open) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                event.stopPropagation();
                setOpen(false);
            } else if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'c') {
                event.preventDefault();
                void handleCopy();
            }
        };
        window.addEventListener('keydown', onKeyDown, true);
        return () => window.removeEventListener('keydown', onKeyDown, true);
    }, [open, handleCopy]);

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
                    'relative z-10 w-full max-w-3xl mx-4 rounded-xl shadow-2xl overflow-hidden',
                    'bg-white text-gray-800 border border-gray-200/60',
                    'dark:bg-neutral-800 dark:text-gray-100 dark:border-neutral-700/50 dark:shadow-black/30'
                )}
            >
                <div className="flex items-center justify-between px-5 pt-4 pb-3">
                    <div className="flex items-center gap-2">
                        <Camera size={15} className="text-muted-foreground" />
                        <h3 className="text-base font-medium leading-none tracking-tight">{t('capture.title')}</h3>
                    </div>
                    <Button variant="ghost" size="sm" className="h-7 w-7 p-0" onClick={() => setOpen(false)} aria-label={t('common.close')}>
                        <X size={14} />
                    </Button>
                </div>

                <div className="flex gap-5 px-5 pb-4">
                    {/* Preview */}
                    <div className="flex-1 min-w-0 rounded-lg border border-border/50 overflow-hidden flex items-center justify-center" style={CHECKER_STYLE}>
                        <canvas ref={previewCanvasRef} className="max-w-full max-h-[52vh] object-contain block" />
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
