'use client';

import { cn } from '@/lib/utils';
import i18n from '@/lib/i18n';
import { memo, useEffect, useRef, useState, useCallback, useId, useLayoutEffect } from 'react';
import { Infographic } from '@antv/infographic';
import { useTheme, useSettings } from '@/hooks';
import { Check, Copy, Download, Image, RotateCcw, ZoomIn, ZoomOut, Maximize2, X } from 'lucide-react';
import { createPortal } from 'react-dom';
import { settingsSyncClient } from '@/lib/settingsSync';

interface InfographicBlockProps {
    code: string;
    className?: string;
    positionKey?: string;
}

/**
 * Infographic block component that renders AntV Infographic DSL
 * Supports streaming rendering - updates as more content arrives
 */
export const InfographicBlock = memo(function InfographicBlock({ code, className, positionKey }: InfographicBlockProps) {
    // Generate a unique ID for the container to ensure AntV Infographic can distinguish between instances
    const reactId = useId();
    const containerId = `infographic-${positionKey || reactId.replace(/:/g, '-')}`;
    const containerRef = useRef<HTMLDivElement>(null);
    const infographicRef = useRef<Infographic | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [copiedCode, setCopiedCode] = useState(false);
    const [copiedPng, setCopiedPng] = useState(false);
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const { settings } = useSettings();
    // Track theme config to re-render when theme changes
    const currentThemeName = isDark ? settings?.themeConfig?.darkTheme : settings?.themeConfig?.lightTheme;
    const pluginThemeId = settings?.themeConfig?.pluginThemeId;
    // Track plugin theme changes via IPC events (for immediate updates before settings are saved)
    const [pluginThemeVersion, setPluginThemeVersion] = useState(0);

    // Track the last rendered code to avoid duplicate renders
    const lastRenderedCodeRef = useRef<string>('');

    // Zoom and pan state
    const [scale, setScale] = useState(1);
    const [translate, setTranslate] = useState({ x: 0, y: 0 });
    const [isDragging, setIsDragging] = useState(false);
    const dragStartRef = useRef({ x: 0, y: 0 });
    const translateStartRef = useRef({ x: 0, y: 0 });
    const wrapperRef = useRef<HTMLDivElement>(null);

    // Fullscreen preview state
    const [isFullscreen, setIsFullscreen] = useState(false);
    const [fullscreenScale, setFullscreenScale] = useState(1);
    const [fullscreenTranslate, setFullscreenTranslate] = useState({ x: 0, y: 0 });
    const [isFullscreenDragging, setIsFullscreenDragging] = useState(false);
    const fullscreenDragStartRef = useRef({ x: 0, y: 0 });
    const fullscreenTranslateStartRef = useRef({ x: 0, y: 0 });

    const handleCopyCode = useCallback(async () => {
        try {
            await navigator.clipboard.writeText(code);
            setCopiedCode(true);
            setTimeout(() => setCopiedCode(false), 2000);
        } catch (err) {
            console.error('Failed to copy code:', err);
        }
    }, [code]);

    const handleDownloadSvg = useCallback(() => {
        try {
            const svgElement = containerRef.current?.querySelector('svg');
            if (!svgElement) {
                console.error('No SVG element found');
                return;
            }
            // Clone and add xmlns if missing
            const clonedSvg = svgElement.cloneNode(true) as SVGElement;
            if (!clonedSvg.getAttribute('xmlns')) {
                clonedSvg.setAttribute('xmlns', 'http://www.w3.org/2000/svg');
            }
            const svgString = new XMLSerializer().serializeToString(clonedSvg);
            const blob = new Blob([svgString], { type: 'image/svg+xml' });
            const url = URL.createObjectURL(blob);
            const link = document.createElement('a');
            link.href = url;
            link.download = 'infographic.svg';
            document.body.appendChild(link);
            link.click();
            document.body.removeChild(link);
            URL.revokeObjectURL(url);
        } catch (err) {
            console.error('Failed to download SVG:', err);
        }
    }, []);

    const handleCopyPng = useCallback(async () => {
        try {
            if (!infographicRef.current) {
                console.error('No infographic instance');
                return;
            }

            // Use the library's built-in toDataURL method
            const dataUrl = await infographicRef.current.toDataURL({ type: 'png', dpr: 2 });

            // Use Electron's clipboard API
            await window.electronClipboard?.writeImage(dataUrl);
            setCopiedPng(true);
            setTimeout(() => setCopiedPng(false), 2000);
        } catch (err) {
            console.error('Failed to copy PNG:', err);
        }
    }, []);

    // Zoom handlers
    const handleZoomIn = useCallback(() => {
        setScale(s => Math.min(s * 1.2, 5));
    }, []);

    const handleZoomOut = useCallback(() => {
        setScale(s => Math.max(s / 1.2, 0.2));
    }, []);

    const handleResetZoom = useCallback(() => {
        setScale(1);
        setTranslate({ x: 0, y: 0 });
    }, []);

    // Mouse wheel zoom (with Ctrl/Cmd)
    const handleWheel = useCallback((e: React.WheelEvent) => {
        if (e.ctrlKey || e.metaKey) {
            e.preventDefault();
            const delta = e.deltaY > 0 ? 0.9 : 1.1;
            setScale(s => Math.min(Math.max(s * delta, 0.2), 5));
        }
    }, []);

    // Pan handlers
    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            if (e.button !== 0) return; // Only left click
            setIsDragging(true);
            dragStartRef.current = { x: e.clientX, y: e.clientY };
            translateStartRef.current = { ...translate };
        },
        [translate]
    );

    const handleMouseMove = useCallback(
        (e: React.MouseEvent) => {
            if (!isDragging) return;
            const dx = e.clientX - dragStartRef.current.x;
            const dy = e.clientY - dragStartRef.current.y;
            setTranslate({
                x: translateStartRef.current.x + dx,
                y: translateStartRef.current.y + dy,
            });
        },
        [isDragging]
    );

    const handleMouseUp = useCallback(() => {
        setIsDragging(false);
    }, []);

    const handleMouseLeave = useCallback(() => {
        setIsDragging(false);
    }, []);

    const isZoomed = scale !== 1 || translate.x !== 0 || translate.y !== 0;

    // Fullscreen handlers
    const handleOpenFullscreen = useCallback(() => {
        setIsFullscreen(true);
        setFullscreenScale(1);
        setFullscreenTranslate({ x: 0, y: 0 });
    }, []);

    const handleCloseFullscreen = useCallback(() => {
        setIsFullscreen(false);
    }, []);

    const handleFullscreenZoomIn = useCallback(() => {
        setFullscreenScale(s => Math.min(s * 1.2, 5));
    }, []);

    const handleFullscreenZoomOut = useCallback(() => {
        setFullscreenScale(s => Math.max(s / 1.2, 0.2));
    }, []);

    const handleFullscreenResetZoom = useCallback(() => {
        setFullscreenScale(1);
        setFullscreenTranslate({ x: 0, y: 0 });
    }, []);

    const handleFullscreenWheel = useCallback((e: React.WheelEvent) => {
        e.preventDefault();
        const delta = e.deltaY > 0 ? 0.95 : 1.05;
        setFullscreenScale(s => Math.min(Math.max(s * delta, 0.2), 5));
    }, []);

    const handleFullscreenMouseDown = useCallback(
        (e: React.MouseEvent) => {
            if (e.button !== 0) return;
            setIsFullscreenDragging(true);
            fullscreenDragStartRef.current = { x: e.clientX, y: e.clientY };
            fullscreenTranslateStartRef.current = { ...fullscreenTranslate };
        },
        [fullscreenTranslate]
    );

    const handleFullscreenMouseMove = useCallback(
        (e: React.MouseEvent) => {
            if (!isFullscreenDragging) return;
            const dx = e.clientX - fullscreenDragStartRef.current.x;
            const dy = e.clientY - fullscreenDragStartRef.current.y;
            setFullscreenTranslate({
                x: fullscreenTranslateStartRef.current.x + dx,
                y: fullscreenTranslateStartRef.current.y + dy,
            });
        },
        [isFullscreenDragging]
    );

    const handleFullscreenMouseUp = useCallback(() => {
        setIsFullscreenDragging(false);
    }, []);

    const isFullscreenZoomed = fullscreenScale !== 1 || fullscreenTranslate.x !== 0 || fullscreenTranslate.y !== 0;

    // Handle escape key for fullscreen
    useEffect(() => {
        if (!isFullscreen) return;
        const handleEscape = (e: KeyboardEvent) => {
            if (e.key === 'Escape') {
                handleCloseFullscreen();
            }
        };
        document.addEventListener('keydown', handleEscape);
        document.body.style.overflow = 'hidden';
        return () => {
            document.removeEventListener('keydown', handleEscape);
            document.body.style.overflow = '';
        };
    }, [isFullscreen, handleCloseFullscreen]);

    // Listen for theme changes via IPC events and WebSocket messages
    // This ensures infographic updates immediately when theme is applied/cleared
    useEffect(() => {
        const handleThemeChange = () => {
            // Increment version to trigger re-render and theme update
            setPluginThemeVersion(v => v + 1);
        };

        // Listen for plugin theme IPC events
        let unsubscribeApply: (() => void) | undefined;
        let unsubscribeClear: (() => void) | undefined;
        if (typeof window !== 'undefined' && window.pluginTheme) {
            unsubscribeApply = window.pluginTheme.onApply(handleThemeChange);
            unsubscribeClear = window.pluginTheme.onClear(handleThemeChange);
        }

        // Listen for built-in theme preview WebSocket messages
        const unsubscribeSettings = settingsSyncClient.addSettingsListener(message => {
            if (message.type === 'theme_preview') {
                handleThemeChange();
            }
        });

        return () => {
            unsubscribeApply?.();
            unsubscribeClear?.();
            unsubscribeSettings();
        };
    }, []);

    // Initialize infographic instance synchronously using useLayoutEffect
    // This ensures the instance is ready before any render effects run
    // Re-create instance when theme changes to apply the correct built-in theme
    useLayoutEffect(() => {
        if (!containerRef.current) return;

        // Create new Infographic instance with the correct theme
        // Use container width or default to a reasonable size
        const containerWidth = containerRef.current.clientWidth || 600;
        infographicRef.current = new Infographic({
            container: containerRef.current,
            width: Math.max(containerWidth, 400),
            padding: 20,
            editable: false,
            theme: isDark ? 'dark' : 'default',
        });

        return () => {
            // Cleanup on unmount or theme change
            if (infographicRef.current) {
                try {
                    infographicRef.current.destroy?.();
                } catch {
                    // Ignore cleanup errors
                }
                infographicRef.current = null;
            }
            lastRenderedCodeRef.current = '';
        };
    }, [containerId, isDark]);

    // Render/update infographic when code or theme changes
    useEffect(() => {
        if (!infographicRef.current) return;

        // Skip if code is empty or just whitespace
        const trimmedCode = code.trim();
        if (!trimmedCode) return;

        const doRender = () => {
            if (!infographicRef.current) return;

            // Prepare code - fix DSL format and inject dark theme if needed
            let finalCode = trimmedCode;

            // Check if the DSL is missing the 'infographic' prefix
            // Valid DSL should start with 'infographic <template-name>'
            const lines = finalCode.split('\n');
            const firstNonEmptyLineIndex = lines.findIndex(line => line.trim().length > 0);
            if (firstNonEmptyLineIndex !== -1) {
                const firstLine = lines[firstNonEmptyLineIndex].trim();
                // If first line doesn't start with 'infographic ', add the prefix
                if (!firstLine.startsWith('infographic ')) {
                    // The first line should be the template name, prepend 'infographic '
                    lines[firstNonEmptyLineIndex] = 'infographic ' + firstLine;
                    finalCode = lines.join('\n');
                }
            }

            // Fix incorrectly nested theme (LLM sometimes puts theme inside data)
            // Theme should be at root level, not inside data block
            {
                const codeLines = finalCode.split('\n');
                const dataLineIndex = codeLines.findIndex(line => line.trim() === 'data' || line.trim().startsWith('data '));
                if (dataLineIndex !== -1) {
                    const dataIndent = codeLines[dataLineIndex].match(/^(\s*)/)?.[1]?.length || 0;
                    // Look for theme inside data block (indented more than data)
                    let themeStartIndex = -1;
                    let themeEndIndex = -1;
                    for (let i = dataLineIndex + 1; i < codeLines.length; i++) {
                        const line = codeLines[i];
                        const lineIndent = line.match(/^(\s*)/)?.[1]?.length || 0;
                        const trimmedLine = line.trim();
                        // If we hit a line at same or less indent than data, we're out of data block
                        if (trimmedLine && lineIndent <= dataIndent) break;
                        // Found theme inside data
                        if (trimmedLine === 'theme' || trimmedLine.startsWith('theme ')) {
                            themeStartIndex = i;
                            const themeIndent = lineIndent;
                            // Find end of theme block
                            for (let j = i + 1; j < codeLines.length; j++) {
                                const nextLine = codeLines[j];
                                const nextIndent = nextLine.match(/^(\s*)/)?.[1]?.length || 0;
                                const nextTrimmed = nextLine.trim();
                                // Theme block ends when we hit a line at same or less indent
                                if (nextTrimmed && nextIndent <= themeIndent) {
                                    themeEndIndex = j;
                                    break;
                                }
                            }
                            if (themeEndIndex === -1) themeEndIndex = codeLines.length;
                            break;
                        }
                    }
                    // If theme was found inside data, extract and move it
                    if (themeStartIndex !== -1) {
                        const themeBlock = codeLines.slice(themeStartIndex, themeEndIndex);
                        // Remove indentation to make it root level
                        const themeIndent = themeBlock[0].match(/^(\s*)/)?.[1]?.length || 0;
                        const fixedThemeBlock = themeBlock.map(line => {
                            const lineIndent = line.match(/^(\s*)/)?.[1]?.length || 0;
                            return line.slice(Math.min(lineIndent, themeIndent));
                        });
                        // Remove theme from inside data
                        codeLines.splice(themeStartIndex, themeEndIndex - themeStartIndex);
                        // Find infographic line and insert theme after it
                        const infographicIdx = codeLines.findIndex(line => line.trim().startsWith('infographic '));
                        if (infographicIdx !== -1) {
                            codeLines.splice(infographicIdx + 1, 0, ...fixedThemeBlock);
                        }
                        finalCode = codeLines.join('\n');
                    }
                }
            }

            // Always apply the correct theme based on current mode
            // First, remove any existing theme block to replace it
            {
                const codeLines = finalCode.split('\n');
                // Find theme at root level (not inside data block)
                let themeStartIndex = -1;
                let themeEndIndex = -1;
                for (let i = 0; i < codeLines.length; i++) {
                    const line = codeLines[i];
                    const trimmedLine = line.trim();
                    const lineIndent = line.match(/^(\s*)/)?.[1]?.length || 0;
                    // Theme at root level (indent 0)
                    if (lineIndent === 0 && (trimmedLine === 'theme' || trimmedLine.startsWith('theme '))) {
                        themeStartIndex = i;
                        // Find end of theme block
                        for (let j = i + 1; j < codeLines.length; j++) {
                            const nextLine = codeLines[j];
                            const nextIndent = nextLine.match(/^(\s*)/)?.[1]?.length || 0;
                            const nextTrimmed = nextLine.trim();
                            // Theme block ends when we hit a non-empty line at indent 0
                            if (nextTrimmed && nextIndent === 0) {
                                themeEndIndex = j;
                                break;
                            }
                        }
                        if (themeEndIndex === -1) themeEndIndex = codeLines.length;
                        break;
                    }
                }
                // Remove existing theme block if found
                if (themeStartIndex !== -1) {
                    codeLines.splice(themeStartIndex, themeEndIndex - themeStartIndex);
                    finalCode = codeLines.join('\n');
                }
            }

            // Don't inject theme in DSL - let the API handle it
            // Theme is set via constructor and update() call

            // Build theme config once — reused for both render and theme-only updates
            const computedStyle = getComputedStyle(document.documentElement);
            const getVar = (name: string) => computedStyle.getPropertyValue(name).trim();

            const colorPrimary = getVar('--primary') || (isDark ? '#61afef' : '#7299a0');
            const palette = [
                getVar('--chart-1') || colorPrimary,
                getVar('--chart-4') || (isDark ? '#98c379' : '#50a14f'), // green
                getVar('--chart-2') || (isDark ? '#c678dd' : '#a626a4'), // purple
                getVar('--chart-5') || (isDark ? '#e06c75' : '#e45649'), // red
                getVar('--chart-3') || (isDark ? '#d19a66' : '#c18401'), // yellow
            ];
            const colorBg = isDark ? getVar('--background') || '#282c34' : getVar('--popover') || '#eef2f6';
            const themeUpdate = {
                theme: isDark ? ('dark' as const) : ('default' as const),
                themeConfig: { colorBg, colorPrimary, palette },
            };

            // Only re-render if code has changed
            const codeChanged = finalCode !== lastRenderedCodeRef.current;
            if (codeChanged) {
                try {
                    // Render the infographic DSL
                    // The library is designed to handle streaming/incomplete DSL gracefully
                    infographicRef.current.render(finalCode);
                    lastRenderedCodeRef.current = finalCode;
                    setError(null);
                } catch (err) {
                    // Don't show errors during streaming - the DSL might be incomplete
                    console.debug('Infographic render error (may be incomplete DSL):', err);
                    return;
                }
            }

            // Apply theme synchronously right after render so the SVG never flashes
            // with default colors. render() resets to the built-in theme preset,
            // so we must re-apply custom colors immediately.
            try {
                infographicRef.current.update(themeUpdate);
            } catch (err) {
                console.debug('Infographic theme update error:', err);
            }
        };

        doRender();
    }, [code, isDark, currentThemeName, pluginThemeId, pluginThemeVersion]);

    return (
        <div
            className={cn('my-4 w-full overflow-hidden rounded-xl border border-border bg-popover dark:bg-background', className)}
            data-streamdown="infographic-block"
        >
            <div className="flex items-center justify-between bg-muted/80 px-3 py-1 text-muted-foreground text-xs" data-streamdown="infographic-block-header">
                <span className="ml-1 font-mono lowercase">infographic</span>
                <div className="flex items-center gap-1">
                    <button
                        onClick={handleZoomOut}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title={i18n.t('infographic.zoomOut')}
                    >
                        <ZoomOut className="size-3.5" />
                    </button>
                    <button
                        onClick={handleZoomIn}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title={i18n.t('infographic.zoomIn')}
                    >
                        <ZoomIn className="size-3.5" />
                    </button>
                    {isZoomed && (
                        <button
                            onClick={handleResetZoom}
                            className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                            title={i18n.t('infographic.resetZoom')}
                        >
                            <RotateCcw className="size-3.5" />
                        </button>
                    )}
                    <div className="mx-1 h-4 w-px bg-border" />
                    <button
                        onClick={handleCopyCode}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title={copiedCode ? i18n.t('codeBlock.copied') : i18n.t('infographic.copySourceCode')}
                    >
                        {copiedCode ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                    </button>
                    <button
                        onClick={handleDownloadSvg}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title={i18n.t('infographic.downloadSvg')}
                    >
                        <Download className="size-3.5" />
                    </button>
                    <button
                        onClick={handleCopyPng}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title={copiedPng ? i18n.t('codeBlock.copied') : i18n.t('infographic.copyAsPng')}
                    >
                        {copiedPng ? <Check className="size-3.5" /> : <Image className="size-3.5" />}
                    </button>
                    <div className="mx-1 h-4 w-px bg-border" />
                    <button
                        onClick={handleOpenFullscreen}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title={i18n.t('infographic.viewFullscreen')}
                    >
                        <Maximize2 className="size-3.5" />
                    </button>
                </div>
            </div>
            <div
                className="overflow-auto flex justify-center"
                data-streamdown="infographic-block-body"
                ref={wrapperRef}
                onWheel={handleWheel}
                onMouseDown={handleMouseDown}
                onMouseMove={handleMouseMove}
                onMouseUp={handleMouseUp}
                onMouseLeave={handleMouseLeave}
                style={{ cursor: isDragging ? 'grabbing' : 'grab' }}
            >
                {error ? (
                    <div className="text-destructive text-sm">{error}</div>
                ) : (
                    <div
                        id={containerId}
                        ref={containerRef}
                        className="py-4 [&_svg]:rounded-lg select-none"
                        style={{
                            transform: `translate(${translate.x}px, ${translate.y}px) scale(${scale})`,
                            transformOrigin: 'center center',
                            transition: isDragging ? 'none' : 'transform 0.1s ease-out',
                        }}
                    />
                )}
            </div>

            {/* Fullscreen Preview Modal */}
            {isFullscreen &&
                createPortal(
                    <div
                        className="fixed inset-0 z-50 flex flex-col bg-background/95 backdrop-blur-md"
                        style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                    >
                        {/* Header with controls */}
                        <div
                            className="relative z-10 flex items-center justify-end px-4 py-3 border-b border-border/50"
                            style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                        >
                            <div className="flex items-center gap-1">
                                <button
                                    onClick={handleFullscreenZoomOut}
                                    className="flex items-center gap-1 rounded px-2 py-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                    title={i18n.t('infographic.zoomOut')}
                                >
                                    <ZoomOut className="size-4" />
                                </button>
                                <span className="text-muted-foreground text-xs min-w-[3rem] text-center">{Math.round(fullscreenScale * 100)}%</span>
                                <button
                                    onClick={handleFullscreenZoomIn}
                                    className="flex items-center gap-1 rounded px-2 py-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                    title={i18n.t('infographic.zoomIn')}
                                >
                                    <ZoomIn className="size-4" />
                                </button>
                                {isFullscreenZoomed && (
                                    <button
                                        onClick={handleFullscreenResetZoom}
                                        className="flex items-center gap-1 rounded px-2 py-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                        title={i18n.t('infographic.resetZoom')}
                                    >
                                        <RotateCcw className="size-4" />
                                    </button>
                                )}
                                <div className="mx-2 h-5 w-px bg-border" />
                                <button
                                    onClick={handleCloseFullscreen}
                                    className="flex items-center gap-1 rounded px-2 py-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                    title={i18n.t('common.closeEsc')}
                                >
                                    <X className="size-4" />
                                </button>
                            </div>
                        </div>

                        {/* Image container */}
                        <div
                            className="flex-1 overflow-hidden flex items-center justify-center"
                            onWheel={handleFullscreenWheel}
                            onMouseDown={handleFullscreenMouseDown}
                            onMouseMove={handleFullscreenMouseMove}
                            onMouseUp={handleFullscreenMouseUp}
                            onMouseLeave={handleFullscreenMouseUp}
                            style={{ cursor: isFullscreenDragging ? 'grabbing' : 'grab' }}
                        >
                            <div
                                className="[&_svg]:rounded-lg select-none"
                                style={{
                                    transform: `translate(${fullscreenTranslate.x}px, ${fullscreenTranslate.y}px) scale(${fullscreenScale})`,
                                    transformOrigin: 'center center',
                                    transition: isFullscreenDragging ? 'none' : 'transform 0.1s ease-out',
                                }}
                                dangerouslySetInnerHTML={{
                                    // Only extract the SVG element to avoid copying library toolbars
                                    __html: containerRef.current?.querySelector('svg')?.outerHTML || '',
                                }}
                            />
                        </div>

                        {/* Hint */}
                        <div className="text-center py-2 text-muted-foreground/60 text-xs">Scroll to zoom • Drag to pan • Press Esc to close</div>
                    </div>,
                    document.body
                )}
        </div>
    );
});
