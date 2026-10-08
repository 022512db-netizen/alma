import { useCallback, useEffect, useRef, useState, useMemo } from 'react';
import { createPortal } from 'react-dom';
import { X, Code2, Eye, Copy, Download, Check, Maximize2, Minimize2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import { windowChromeRightPadding } from '@/lib/windowChrome';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';
import { useArtifactPanelContext } from '@/contexts/useArtifactPanelContext';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { WindowControls } from '@/components/WindowControls';
import { ARTIFACT_PANEL_DEFAULTS } from '@/types/artifact';
import { ArtifactContent } from './ArtifactContent';
import { ArtifactTabs } from './ArtifactTabs';
import { useI18n } from '@/hooks';
import { writeTextToClipboard } from '@/lib/clipboard';

export function ArtifactPanel() {
    const { t } = useI18n();
    const { isMac, isIOS, platform, windowControlsHidden } = usePlatformContext();
    const isWin98Theme = useIsWin98Theme();
    const { collapsed: mainSidebarCollapsed, width: mainSidebarWidth } = useSidebarContext();
    const {
        isOpen,
        setIsOpen,
        width,
        setWidth,
        isResizing,
        setIsResizing,
        activeArtifactId,
        setActiveArtifactId,
        viewMode,
        setViewMode,
        artifacts,
        removeArtifact,
    } = useArtifactPanelContext();

    const [copySuccess, setCopySuccess] = useState(false);
    const [isFullscreen, setIsFullscreen] = useState(false);
    const panelRef = useRef<HTMLDivElement>(null);
    const resizeRef = useRef({ startX: 0, startWidth: width });

    // The panel may be dragged all the way to the main sidebar's edge — squeezing the chat
    // column to nothing is allowed (the Outputs button dodges into the panel header and the
    // floating icon rail hides itself when it runs out of room). The stored width is clamped
    // to the same bound (not just CSS maxWidth) so drag-resizing never fights an invisible
    // off-screen width — a stored width past the cap would otherwise add dead drag travel
    // before the panel visibly moves.
    const [windowWidth, setWindowWidth] = useState(() => (typeof window !== 'undefined' ? window.innerWidth : 0));
    useEffect(() => {
        const onResize = () => setWindowWidth(window.innerWidth);
        window.addEventListener('resize', onResize);
        return () => window.removeEventListener('resize', onResize);
    }, []);
    const maxDockWidth = Math.max(320, windowWidth - (mainSidebarCollapsed ? 0 : mainSidebarWidth));
    useEffect(() => {
        if (!isFullscreen && width > maxDockWidth) setWidth(maxDockWidth);
    }, [width, maxDockWidth, isFullscreen, setWidth]);

    const activeArtifact = useMemo(() => {
        return artifacts.find(a => a.id === activeArtifactId) || artifacts[0] || null;
    }, [artifacts, activeArtifactId]);

    // Update activeArtifactId if current active is not in list
    useEffect(() => {
        if (artifacts.length > 0 && !artifacts.some(a => a.id === activeArtifactId)) {
            setActiveArtifactId(artifacts[0].id);
        }
    }, [artifacts, activeArtifactId, setActiveArtifactId]);

    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            resizeRef.current = { startX: e.clientX, startWidth: width };
            setIsResizing(true);
        },
        [setIsResizing, width]
    );

    useEffect(() => {
        if (!isResizing) return;

        const handleMouseMove = (e: MouseEvent) => {
            // Resize from left edge, so decreasing X increases width
            const { startX, startWidth } = resizeRef.current;
            const deltaX = startX - e.clientX;
            const newWidth = startWidth + deltaX;
            const constrainedWidth = Math.min(maxDockWidth, Math.max(ARTIFACT_PANEL_DEFAULTS.minWidth, newWidth));
            setWidth(constrainedWidth);
        };

        const handleMouseUp = () => {
            setIsResizing(false);
        };

        document.addEventListener('mousemove', handleMouseMove);
        document.addEventListener('mouseup', handleMouseUp);

        return () => {
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
        };
    }, [isResizing, setWidth, setIsResizing, maxDockWidth]);

    const handleClose = useCallback(() => {
        setIsOpen(false);
    }, [setIsOpen]);

    const handleCloseTab = useCallback(
        (id: string) => {
            removeArtifact(id);
            if (artifacts.length <= 1) {
                setIsOpen(false);
            }
        },
        [removeArtifact, artifacts.length, setIsOpen]
    );

    const handleCopy = useCallback(async () => {
        if (!activeArtifact) return;
        try {
            await writeTextToClipboard(activeArtifact.content);
            setCopySuccess(true);
            setTimeout(() => setCopySuccess(false), 1500);
        } catch (err) {
            console.error('Failed to copy:', err);
        }
    }, [activeArtifact]);

    const handleDownload = useCallback(() => {
        if (!activeArtifact) return;

        const extensionMap: Record<string, string> = {
            html: 'html',
            react: 'tsx',
            svg: 'svg',
            mermaid: 'mmd',
            markdown: 'md',
            code: activeArtifact.language || 'txt',
        };

        const extension = extensionMap[activeArtifact.type] || 'txt';
        const filename = `${activeArtifact.title.replace(/[^a-z0-9]/gi, '_').toLowerCase()}.${extension}`;
        const blob = new Blob([activeArtifact.content], { type: 'text/plain' });
        const url = URL.createObjectURL(blob);
        const link = document.createElement('a');
        link.href = url;
        link.download = filename;
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
        URL.revokeObjectURL(url);
    }, [activeArtifact]);

    const toggleFullscreen = useCallback(() => {
        setIsFullscreen(prev => !prev);
    }, []);

    if (!isOpen || artifacts.length === 0) {
        return null;
    }

    const panelContent = (
        <div
            ref={panelRef}
            data-right-dock={isFullscreen ? undefined : ''}
            className={cn(
                'relative flex flex-col border-l border-border/50 bg-background',
                isResizing ? 'select-none' : 'transition-all duration-200',
                isFullscreen && 'fixed inset-0 z-[110] border-l-0'
            )}
            style={{
                width: isFullscreen ? '100%' : width,
                // Safety net for the one render before the width-clamp effect lands.
                maxWidth: isFullscreen ? undefined : maxDockWidth,
            }}
        >
            {/* Resize handle */}
            {!isFullscreen && (
                <div
                    className="absolute left-0 top-0 bottom-0 w-1 cursor-col-resize hover:bg-primary/20 transition-colors z-10"
                    onMouseDown={handleMouseDown}
                />
            )}

            {/* Header */}
            <div
                data-artifact-panel-header
                className="relative z-20 flex flex-wrap items-center justify-between gap-x-3 gap-y-1 min-h-12 px-3 py-2 border-b border-border/50 shrink-0"
                style={
                    {
                        paddingRight: isFullscreen ? undefined : windowChromeRightPadding(platform, isWin98Theme, windowControlsHidden),
                        WebkitAppRegion: isFullscreen ? 'drag' : undefined,
                    } as React.CSSProperties
                }
            >
                <div className="flex items-center gap-3 min-w-16 flex-1 overflow-hidden">
                    {/* In fullscreen the panel covers the whole window — and via the portal it also
                        covers the app's own DOM traffic-light controls (macOS native ones are parked
                        off-screen). Re-host them here, inline with the title, so they stay visible AND
                        vertically aligned with it. pl-2 + the header's px-3 = the app's usual 20px inset. */}
                    {isFullscreen && isMac && (
                        <div className="shrink-0 pl-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                            <WindowControls />
                        </div>
                    )}
                    <span className="text-sm font-medium truncate">{activeArtifact?.title || t('artifact.panel.title')}</span>
                </div>
                <div
                    className="flex flex-wrap items-center gap-1 min-w-0"
                    style={isFullscreen ? ({ WebkitAppRegion: 'no-drag' } as React.CSSProperties) : undefined}
                >
                    {/* View mode toggle */}
                    <div className="flex items-center border rounded-md p-0.5 mr-2">
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    size="icon-xs"
                                    variant={viewMode === 'preview' ? 'secondary' : 'ghost'}
                                    aria-label={t('artifact.viewMode.preview')}
                                    onClick={() => setViewMode('preview')}
                                >
                                    <Eye className="size-3.5" />
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t('artifact.viewMode.preview')}</TooltipContent>
                        </Tooltip>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    size="icon-xs"
                                    variant={viewMode === 'code' ? 'secondary' : 'ghost'}
                                    aria-label={t('artifact.viewMode.code')}
                                    onClick={() => setViewMode('code')}
                                >
                                    <Code2 className="size-3.5" />
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t('artifact.viewMode.code')}</TooltipContent>
                        </Tooltip>
                    </div>

                    <Tooltip>
                        <TooltipTrigger asChild>
                            <Button
                                size="icon-xs"
                                variant="ghost"
                                className={cn(copySuccess && 'text-green-600 dark:text-green-400')}
                                aria-label={t('artifact.actions.copy')}
                                onClick={handleCopy}
                            >
                                {copySuccess ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent>{t('artifact.actions.copy')}</TooltipContent>
                    </Tooltip>

                    <Tooltip>
                        <TooltipTrigger asChild>
                            <Button size="icon-xs" variant="ghost" aria-label={t('artifact.actions.download')} onClick={handleDownload}>
                                <Download className="size-3.5" />
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent>{t('artifact.actions.download')}</TooltipContent>
                    </Tooltip>

                    <Tooltip>
                        <TooltipTrigger asChild>
                            <Button
                                size="icon-xs"
                                variant="ghost"
                                aria-label={isFullscreen ? t('artifact.actions.exitFullscreen') : t('artifact.actions.fullscreen')}
                                onClick={toggleFullscreen}
                            >
                                {isFullscreen ? <Minimize2 className="size-3.5" /> : <Maximize2 className="size-3.5" />}
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent>{isFullscreen ? t('artifact.actions.exitFullscreen') : t('artifact.actions.fullscreen')}</TooltipContent>
                    </Tooltip>

                    <Tooltip>
                        <TooltipTrigger asChild>
                            <Button size="icon-xs" variant="ghost" aria-label={t('common.close')} onClick={handleClose}>
                                <X className="size-3.5" />
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent>{t('common.close')}</TooltipContent>
                    </Tooltip>
                    {isFullscreen && !isMac && !isIOS && platform !== 'connected' && <WindowControls />}
                </div>
            </div>

            {/* Tabs */}
            {artifacts.length > 1 && <ArtifactTabs artifacts={artifacts} activeId={activeArtifactId} onSelect={setActiveArtifactId} onClose={handleCloseTab} />}

            {/* Content */}
            <div className="relative flex-1 overflow-hidden">{activeArtifact && <ArtifactContent artifact={activeArtifact} viewMode={viewMode} />}</div>
        </div>
    );

    // In fullscreen the panel is `fixed inset-0`, but it lives inside Layout's
    // `relative z-10` right-dock wrapper — a stacking context that traps its z-110
    // below the root-level z-100 app chrome (sidebar/search/compose buttons), which
    // then paints over it. Portal to <body> so the panel's z-index sits at the root
    // and covers that chrome. (macOS traffic lights are OS-drawn and stay on top —
    // the header already reserves space for them.)
    return isFullscreen ? createPortal(panelContent, document.body) : panelContent;
}
