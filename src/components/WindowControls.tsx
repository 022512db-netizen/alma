import { useState, useEffect, useRef, useCallback, type MouseEvent } from 'react';
import { Minus, Square, X, Maximize2, PanelLeftDashed } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { usePlatformContext } from '@/contexts/usePlatformContext';

interface WindowControlsProps {
    onSidebarToggle?: () => void;
}

// macOS traffic-light modes (main process decides, see setupTrafficLightOverlay):
//  'overlay' — the REAL AppKit buttons sit on top of these balls at alpha≈0.
//              They take the mouse (hover tiling popover, right-click →
//              system arrangement menu, native close/minimize/zoom); the
//              balls are the visuals and mirror AppKit's hover state pushed
//              from main.
//  'dom'     — no native buttons under the balls (retro borderless window,
//              addon unavailable): the balls are fully interactive themselves.
type TrafficLightMode = 'unknown' | 'overlay' | 'dom';

export function WindowControls({ onSidebarToggle }: WindowControlsProps) {
    const { t } = useI18n();
    const { isMac, isIOS, windowControlsHidden } = usePlatformContext();
    const [isMaximized, setIsMaximized] = useState(false);
    const [isFullScreen, setIsFullScreen] = useState(false);
    const [isFocused, setIsFocused] = useState(true);
    const [mode, setMode] = useState<TrafficLightMode>(isMac ? 'unknown' : 'dom');
    const [nativeHovered, setNativeHovered] = useState(false);
    const stripRef = useRef<HTMLDivElement>(null);

    // Overlay mode: tell main where the balls are so the (invisible) native
    // buttons sit exactly on them — the balls are rem-sized, so the UI
    // density setting moves them; re-measure on any layout change.
    const reportRects = useCallback(() => {
        const strip = stripRef.current;
        if (!strip) return;
        const balls = strip.querySelectorAll<HTMLElement>('.mac-traffic-light > div');
        if (balls.length !== 3) return;
        const rects = Array.from(balls, b => {
            const r = b.getBoundingClientRect();
            return { x: r.left, y: r.top, width: r.width, height: r.height };
        });
        if (rects.some(r => r.width <= 0)) return;
        void window.windowControls?.reportTrafficLightRects?.(rects);
    }, []);

    useEffect(() => {
        if (mode !== 'overlay') return;
        reportRects();
        const strip = stripRef.current;
        const ro = typeof ResizeObserver !== 'undefined' && strip ? new ResizeObserver(() => reportRects()) : null;
        if (ro && strip) ro.observe(strip);
        window.addEventListener('resize', reportRects);
        // Font-size/density changes re-layout without resizing the window.
        const html = document.documentElement;
        const mo = typeof MutationObserver !== 'undefined' ? new MutationObserver(() => reportRects()) : null;
        mo?.observe(html, { attributes: true, attributeFilter: ['style', 'class', 'data-ui-density'] });
        return () => {
            ro?.disconnect();
            mo?.disconnect();
            window.removeEventListener('resize', reportRects);
        };
    }, [mode, reportRects]);

    useEffect(() => {
        if (!isMac) return;
        let cancelled = false;
        const api = window.windowControls;
        api?.getTrafficLightsMode?.()
            .then(m => {
                if (!cancelled) setMode(m === 'overlay' ? 'overlay' : 'dom');
            })
            .catch(() => {
                if (!cancelled) setMode('dom');
            });
        const off = api?.onTrafficLightsHover?.(setNativeHovered);
        return () => {
            cancelled = true;
            off?.();
        };
    }, [isMac]);

    useEffect(() => {
        const initializeWindow = async () => {
            if (window.windowControls) {
                setIsMaximized(await window.windowControls.isMaximized());
                setIsFullScreen(await window.windowControls.isFullScreen());
                setIsFocused(await window.windowControls.isFocused());
            }
        };

        initializeWindow();

        const handleWindowStateChange = () => {
            if (window.windowControls) {
                window.windowControls.isMaximized().then(setIsMaximized);
                window.windowControls.isFullScreen().then(setIsFullScreen);
            }
        };

        let cleanupFocusListener: (() => void) | undefined;
        if (window.windowControls && window.windowControls.onFocusChange) {
            cleanupFocusListener = window.windowControls.onFocusChange(setIsFocused);
        }

        const interval = setInterval(handleWindowStateChange, 1000);

        return () => {
            clearInterval(interval);
            if (cleanupFocusListener) {
                cleanupFocusListener();
            }
        };
    }, []);

    const handleMinimize = async () => {
        if (window.windowControls) {
            await window.windowControls.minimize();
        }
    };

    const handleMaximize = async () => {
        if (window.windowControls) {
            const maximized = await window.windowControls.maximize();
            setIsMaximized(maximized);
        }
    };

    const handleFullScreen = async () => {
        if (window.windowControls) {
            const fullscreen = await window.windowControls.fullscreen();
            setIsFullScreen(fullscreen);
        }
    };

    const handleClose = async () => {
        if (window.windowControls) {
            await window.windowControls.close();
        }
    };

    // Right-click on the green ball → the system tiling/arrangement menu.
    // In overlay mode the native button on top already does this (main
    // process binds it); this path serves the DOM-only window shapes.
    const handleZoomContextMenu = (e: MouseEvent<HTMLButtonElement>) => {
        e.preventDefault();
        void window.windowControls?.showTilingMenu?.(e.clientX, e.clientY);
    };

    if (isIOS) {
        return null;
    }

    if (isMac) {
        const overlay = mode === 'overlay';
        const interactive = mode === 'dom';
        // Group hover: CSS :hover for the interactive balls, AppKit's hit
        // state for the overlay (the cursor is on the native button, never
        // on the DOM below it).
        // Literal class names (Tailwind only emits what it can see in source).
        const PALETTE = {
            red: {
                base: 'bg-red-500',
                hover: 'group-hover:bg-red-600',
                hoverOn: 'bg-red-600',
                dimHover: 'group-hover:bg-red-500',
                dimHoverOn: 'bg-red-500',
                glyph: 'text-red-900',
            },
            yellow: {
                base: 'bg-yellow-500',
                hover: 'group-hover:bg-yellow-600',
                hoverOn: 'bg-yellow-600',
                dimHover: 'group-hover:bg-yellow-500',
                dimHoverOn: 'bg-yellow-500',
                glyph: 'text-yellow-900',
            },
            green: {
                base: 'bg-green-500',
                hover: 'group-hover:bg-green-600',
                hoverOn: 'bg-green-600',
                dimHover: 'group-hover:bg-green-500',
                dimHoverOn: 'bg-green-500',
                glyph: 'text-green-900',
            },
        } as const;
        type Color = keyof typeof PALETTE;
        const glyph = overlay ? (nativeHovered ? 'opacity-100' : 'opacity-0') : 'opacity-0 group-hover:opacity-100';
        const ballClass = (color: Color) => {
            const c = PALETTE[color];
            const hover = overlay ? (nativeHovered ? c.hoverOn : '') : c.hover;
            const dimHover = overlay ? (nativeHovered ? c.dimHoverOn : '') : c.dimHover;
            return cn('w-3 h-3 rounded-full transition-colors flex items-center justify-center', isFocused ? cn(c.base, hover) : cn('bg-gray-400', dimHover));
        };
        const glyphClass = (color: Color) => cn('transition-opacity', glyph, isFocused ? PALETTE[color].glyph : 'text-gray-700');
        const buttonClass = cn('mac-traffic-light flex items-center justify-center w-3 h-3 group', overlay && 'pointer-events-none');

        return (
            <div ref={stripRef} className={cn('flex items-center', mode === 'unknown' && 'invisible')} aria-hidden={overlay || undefined}>
                <button
                    onClick={interactive ? handleClose : undefined}
                    className={cn(buttonClass, 'mr-2')}
                    title={overlay ? undefined : t('windowControls.close')}
                    tabIndex={overlay ? -1 : undefined}
                >
                    <div className={ballClass('red')}>
                        <X size={8} className={glyphClass('red')} />
                    </div>
                </button>

                <button
                    onClick={interactive ? handleMinimize : undefined}
                    className={cn(buttonClass, 'mr-2')}
                    title={overlay ? undefined : t('windowControls.minimize')}
                    tabIndex={overlay ? -1 : undefined}
                >
                    <div className={ballClass('yellow')}>
                        <Minus size={8} className={glyphClass('yellow')} />
                    </div>
                </button>

                <button
                    onClick={interactive ? handleFullScreen : undefined}
                    onContextMenu={interactive ? handleZoomContextMenu : undefined}
                    className={buttonClass}
                    title={overlay ? undefined : isFullScreen ? t('windowControls.exitFullscreen') : t('windowControls.fullscreen')}
                    tabIndex={overlay ? -1 : undefined}
                >
                    <div className={ballClass('green')}>
                        {isFullScreen ? <Square size={6} className={glyphClass('green')} /> : <Maximize2 size={6} className={glyphClass('green')} />}
                    </div>
                </button>

                {onSidebarToggle && (
                    <Button variant="ghost" size="sm" onClick={onSidebarToggle} className="ml-2 h-7 w-7 p-0 pointer-events-auto" title={t('sidebar.toggle')}>
                        <PanelLeftDashed size={14} />
                    </Button>
                )}
            </div>
        );
    }

    // Tiling compositors manage windows by keyboard; the cluster only adds a
    // misclick target next to the dock's ×.
    if (windowControlsHidden) {
        return null;
    }

    // Windows/Linux style controls
    return (
        <div className="flex items-center">
            {onSidebarToggle && (
                <Button variant="ghost" size="sm" onClick={onSidebarToggle} className="mr-2 h-7 w-7 p-0" title={t('sidebar.toggle')}>
                    <PanelLeftDashed size={14} />
                </Button>
            )}
            <button
                onClick={handleMinimize}
                className="flex items-center justify-center w-8 h-8 hover:bg-muted rounded transition-colors"
                title={t('windowControls.minimize')}
            >
                <Minus size={14} className="text-muted-foreground" />
            </button>
            <button
                onClick={handleMaximize}
                className="flex items-center justify-center w-8 h-8 hover:bg-muted rounded transition-colors"
                title={isMaximized ? t('windowControls.restore') : t('windowControls.maximize')}
            >
                {isMaximized ? <Square size={12} className="text-muted-foreground" /> : <Maximize2 size={12} className="text-muted-foreground" />}
            </button>
            <button
                onClick={handleClose}
                className="flex items-center justify-center w-8 h-8 bg-transparent hover:bg-destructive hover:text-destructive-foreground rounded transition-colors group"
                title={t('windowControls.close')}
            >
                <X size={14} className="text-muted-foreground group-hover:text-destructive-foreground" />
            </button>
        </div>
    );
}
