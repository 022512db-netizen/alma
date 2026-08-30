import { useState, useEffect } from 'react';
import { Minus, Square, X, Maximize2, PanelLeftDashed } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { useReveal } from '@/contexts/useRevealContext';

interface WindowControlsProps {
    onSidebarToggle?: () => void;
}

export function WindowControls({ onSidebarToggle }: WindowControlsProps) {
    const { t } = useI18n();
    const { isMac, isIOS } = usePlatformContext();
    const { buttonsVisible } = useReveal();
    const [isMaximized, setIsMaximized] = useState(false);
    const [isFullScreen, setIsFullScreen] = useState(false);
    const [isFocused, setIsFocused] = useState(true);
    // macOS: the window carries NATIVE traffic lights positioned exactly where
    // the DOM-drawn ones used to sit — the system buttons bring Sequoia's
    // green-button tiling menu, right-click arrangement, and focus dimming for
    // free. null while unknown; false on retro-borderless windows (no AppKit
    // buttons there), where the DOM fallback below still renders.
    const [hasNative, setHasNative] = useState<boolean | null>(isMac ? null : false);

    useEffect(() => {
        if (!isMac) return;
        let cancelled = false;
        window.windowControls
            ?.hasNativeControls?.()
            .then(v => {
                if (!cancelled) setHasNative(!!v);
            })
            .catch(() => {
                if (!cancelled) setHasNative(false);
            });
        return () => {
            cancelled = true;
        };
    }, [isMac]);

    // The native buttons cannot fade with the DOM reveal — sync their
    // visibility to the reveal state instead so startup still eases in.
    useEffect(() => {
        if (!isMac || !hasNative) return;
        window.windowControls?.setTrafficLightsVisible?.(buttonsVisible).catch(() => {});
    }, [isMac, hasNative, buttonsVisible]);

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

    if (isIOS) {
        return null;
    }

    if (isMac && hasNative !== false) {
        // Native buttons draw themselves at this exact spot (window frame layer,
        // above web content). Keep an equivalent-size placeholder so the strip's
        // layout and drag-region carve-out stay identical; render nothing while
        // the answer is still loading to avoid a one-frame double set.
        return (
            <div className="flex items-center" aria-hidden>
                <div style={{ width: 52, height: 12 }} />
                {onSidebarToggle && (
                    <Button variant="ghost" size="sm" onClick={onSidebarToggle} className="ml-2 h-7 w-7 p-0" title={t('sidebar.toggle')}>
                        <PanelLeftDashed size={14} />
                    </Button>
                )}
            </div>
        );
    }

    if (isMac) {
        return (
            <div className="flex items-center">
                <button
                    onClick={handleClose}
                    className="mac-traffic-light flex items-center justify-center w-3 h-3 mr-2 group"
                    title={t('windowControls.close')}
                >
                    <div
                        className={cn(
                            'w-3 h-3 rounded-full transition-colors flex items-center justify-center',
                            isFocused ? 'bg-red-500 group-hover:bg-red-600' : 'bg-gray-400 group-hover:bg-red-500'
                        )}
                    >
                        <X
                            size={8}
                            className={cn(
                                'transition-opacity',
                                isFocused ? 'text-red-900 opacity-0 group-hover:opacity-100' : 'text-gray-700 opacity-0 group-hover:opacity-100'
                            )}
                        />
                    </div>
                </button>

                <button
                    onClick={handleMinimize}
                    className="mac-traffic-light flex items-center justify-center w-3 h-3 mr-2 group"
                    title={t('windowControls.minimize')}
                >
                    <div
                        className={cn(
                            'w-3 h-3 rounded-full transition-colors flex items-center justify-center',
                            isFocused ? 'bg-yellow-500 group-hover:bg-yellow-600' : 'bg-gray-400 group-hover:bg-yellow-500'
                        )}
                    >
                        <Minus
                            size={8}
                            className={cn(
                                'transition-opacity',
                                isFocused ? 'text-yellow-900 opacity-0 group-hover:opacity-100' : 'text-gray-700 opacity-0 group-hover:opacity-100'
                            )}
                        />
                    </div>
                </button>

                <button
                    onClick={handleFullScreen}
                    className="mac-traffic-light flex items-center justify-center w-3 h-3 group"
                    title={isFullScreen ? t('windowControls.exitFullscreen') : t('windowControls.fullscreen')}
                >
                    <div
                        className={cn(
                            'w-3 h-3 rounded-full transition-colors flex items-center justify-center',
                            isFocused ? 'bg-green-500 group-hover:bg-green-600' : 'bg-gray-400 group-hover:bg-green-500'
                        )}
                    >
                        {isFullScreen ? (
                            <Square
                                size={6}
                                className={cn(
                                    'transition-opacity',
                                    isFocused ? 'text-green-900 opacity-0 group-hover:opacity-100' : 'text-gray-700 opacity-0 group-hover:opacity-100'
                                )}
                            />
                        ) : (
                            <Maximize2
                                size={6}
                                className={cn(
                                    'transition-opacity',
                                    isFocused ? 'text-green-900 opacity-0 group-hover:opacity-100' : 'text-gray-700 opacity-0 group-hover:opacity-100'
                                )}
                            />
                        )}
                    </div>
                </button>

                {onSidebarToggle && (
                    <Button variant="ghost" size="sm" onClick={onSidebarToggle} className="ml-2 h-7 w-7 p-0" title={t('sidebar.toggle')}>
                        <PanelLeftDashed size={14} />
                    </Button>
                )}
            </div>
        );
    } else {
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
}
