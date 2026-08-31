import React, { useState, useEffect } from 'react';
import { createPortal } from 'react-dom';
import { Minus, X, Maximize2, Square, EyeOff, FolderOpen, GitBranch, Package } from 'lucide-react';
import { motion, useReducedMotion } from 'framer-motion';
import { cn } from '@/lib/utils';
import { workspaceDisplayName } from '@/lib/workspaceDisplay';
import { useI18n } from '@/hooks';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { ThreadTitle } from '@/components/ThreadTitle';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';
import { AgentCrewPanel } from '@/components/AgentCrewPanel';
import almaIcon from '@/../public/AppIcons/alma.png';

interface ChatThreadInfo {
    threadId?: string;
    title: string;
    messageCount: number;
    selectedModel?: string;
    isLoading: boolean;
    isIncognito?: boolean;
    workspaceName?: string | null;
    workspacePath?: string | null;
    workspaceIsWorktree?: boolean;
    workspaceIsSession?: boolean;
}

interface TitleBarProps {
    chatThreadInfo?: ChatThreadInfo;
    activeThreadId?: string | null;
    isGeneratingTitle?: boolean;
    newTitle?: string;
    onTitleAnimationComplete?: () => void;
    showBottomShadow?: boolean;
    sidebarCollapsed?: boolean;
}

export function TitleBar({
    chatThreadInfo,
    activeThreadId,
    isGeneratingTitle = false,
    newTitle,
    onTitleAnimationComplete,
    showBottomShadow = false,
    sidebarCollapsed = false,
}: TitleBarProps) {
    const { t } = useI18n();
    const { isMac, isIOS } = usePlatformContext();
    const isWin98Theme = useIsWin98Theme();
    const [isMaximized, setIsMaximized] = useState(false);
    const [visibleThreadInfo, setVisibleThreadInfo] = useState(chatThreadInfo);
    // Measured width of the crew pill (0 when the thread has no crew — the
    // wrapper renders but AgentCrewPanel is null). The centered thread info
    // reserves this much on BOTH sides so it truncates before ever sliding
    // under the pill: the title bar lives inside the CHAT column, so dragging
    // the preview divider moves the right-anchored pill at full speed while
    // the centered text moves at half speed — without the reserve they
    // collide in narrow columns (user recording).
    const crewPillRef = React.useRef<HTMLDivElement | null>(null);
    const [crewPillWidth, setCrewPillWidth] = useState(0);

    useEffect(() => {
        const initializeWindow = async () => {
            if (window.windowControls) {
                setIsMaximized(await window.windowControls.isMaximized());
            }
        };

        initializeWindow();

        // Poll for maximize state changes (for Linux where we use custom buttons)
        const interval = setInterval(async () => {
            if (window.windowControls) {
                setIsMaximized(await window.windowControls.isMaximized());
            }
        }, 1000);

        return () => clearInterval(interval);
    }, []);

    useEffect(() => {
        if (chatThreadInfo) {
            setVisibleThreadInfo(chatThreadInfo);
            return;
        }

        if (activeThreadId) return;

        const clearTimer = window.setTimeout(() => {
            setVisibleThreadInfo(undefined);
        }, 180);

        return () => window.clearTimeout(clearTimer);
    }, [chatThreadInfo, activeThreadId]);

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

    const handleClose = async () => {
        if (window.windowControls) {
            await window.windowControls.close();
        }
    };

    const displayThreadInfo = chatThreadInfo ?? visibleThreadInfo;

    const handleOpenWorkspaceFolder = () => {
        const workspacePath = displayThreadInfo?.workspacePath;
        if (!workspacePath) return;

        // Prefer revealing in Finder/Explorer to avoid issues where opening a directory URL
        // may not switch focus or may open the wrong handler on some platforms.
        if (window.systemFile?.showItemInFolder) {
            window.systemFile.showItemInFolder(workspacePath);
            return;
        }

        if (window.systemFile?.openExternal) {
            window.systemFile.openExternal(`file://${workspacePath}`);
        }
    };

    const handleOpenOutputsFolder = () => {
        const workspacePath = displayThreadInfo?.workspacePath;
        if (!workspacePath) return;
        const outputsPath = `${workspacePath.replace(/[/\\]+$/, '')}/outputs`;
        // Open the Outputs folder itself so its artifacts are visible immediately.
        if (window.systemFile?.openExternal) {
            window.systemFile.openExternal(`file://${outputsPath}`);
            return;
        }
        if (window.systemFile?.showItemInFolder) {
            window.systemFile.showItemInFolder(outputsPath);
        }
    };

    // Track the pill's width live (crew appears/disappears, member count grows).
    useEffect(() => {
        const el = crewPillRef.current;
        if (!el) {
            setCrewPillWidth(0);
            return;
        }
        const observer = new ResizeObserver(() => setCrewPillWidth(el.offsetWidth));
        observer.observe(el);
        setCrewPillWidth(el.offsetWidth);
        return () => observer.disconnect();
    }, [activeThreadId]);

    // Pill right-edge offset within this title bar (see the pill's own comment).
    const crewPillOffset = isMac && !isWin98Theme ? 56 : 116;
    // Symmetric side reserve keeps the text visually centered in the column
    // while guaranteeing its right edge stops short of the pill.
    const crewReserve = crewPillWidth > 0 ? crewPillWidth + crewPillOffset + 8 : 0;
    const centerMaxWidthStyle: React.CSSProperties | undefined = crewReserve > 0 ? { maxWidth: `calc(100% - ${2 * crewReserve}px)` } : undefined;

    const threadMetaNode = displayThreadInfo ? (
        <ThreadMetaSummary
            chatThreadInfo={displayThreadInfo}
            align={isMac ? 'center' : 'left'}
            onOpenWorkspaceFolder={handleOpenWorkspaceFolder}
            onOpenOutputsFolder={handleOpenOutputsFolder}
        />
    ) : null;
    // win98 centers the breadcrumb on the WINDOW (fixed, see win98.css), but the
    // chat column and the artifact dock are sibling z-10 stacking contexts and the
    // dock paints later — a fixed crumb inside the chat column gets painted over by
    // the dock's title band. Portal it to body so it escapes both contexts (same
    // reason the win98 window controls mount at the Layout root).
    const threadMeta = isWin98Theme && isMac && threadMetaNode ? createPortal(threadMetaNode, document.body) : threadMetaNode;

    if (isIOS) {
        return (
            <div
                className={cn(
                    'desktop-title-bar flex items-center justify-center h-11 select-none relative z-50 transition-shadow duration-200',
                    showBottomShadow && 'shadow-[0_2px_8px_rgba(0,0,0,0.15)] border-b border-border/50'
                )}
            >
                {displayThreadInfo ? (
                    <div data-capture-redact="center" className="text-sm font-medium truncate max-w-[70vw] px-3">
                        {displayThreadInfo.title === 'New Chat' ? t('chat.newChat') : displayThreadInfo.title}
                    </div>
                ) : null}
            </div>
        );
    }

    return (
        <div
            className={cn(
                'desktop-title-bar flex items-center h-12 select-none relative z-50 transition-shadow duration-200',
                isMac ? 'justify-center' : 'justify-between',
                showBottomShadow && 'shadow-[0_2px_8px_rgba(0,0,0,0.15)] border-b border-border/50'
            )}
            style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
            onDoubleClick={e => {
                // Transparent frameless windows lose macOS's native
                // double-click-to-zoom, so restore it in-app. Ignore
                // double-clicks that land on interactive children.
                const target = e.target as HTMLElement;
                if (target.closest('button, input, textarea, select, a, [role="button"], [data-no-zoom]')) return;
                window.windowControls?.maximize?.().catch(() => {});
            }}
        >
            {/* Windows 98 theme: the window title pinned to the window's
                absolute top-left (shows only under the win98 theme; the
                min/max/close cluster mounts at Layout root — a fixed element
                here would anchor to a transformed ancestor, not the window). */}
            <>
                <div className="win98-window-title hidden fixed left-2 top-0 z-[60] pointer-events-none" aria-hidden>
                    <img src={almaIcon} alt="" className="win98-title-icon" />
                    {t('app.name')}
                </div>
            </>

            {/* win98: carve the min/max/close corner out of THIS drag surface
                directly — the fixed controls host's own no-drag carve has
                proven unreliable for real-mouse hit testing (buttons dead). */}
            {isWin98Theme && (
                <div className="absolute right-0 top-0 h-full w-[72px]" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties} aria-hidden />
            )}

            {/* macOS style - title centered */}
            {isMac && (
                <div className="flex-1 flex items-center justify-center gap-4 min-w-0">
                    {displayThreadInfo ? (
                        <div data-capture-redact="center" className="text-center min-w-0 overflow-hidden" style={centerMaxWidthStyle}>
                            <div
                                className={cn(
                                    'max-w-[200px] transition-all duration-500 ease-out',
                                    sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none h-0'
                                )}
                            >
                                <ThreadTitle
                                    title={displayThreadInfo.title === 'New Chat' ? t('chat.newChat') : displayThreadInfo.title}
                                    isGenerating={isGeneratingTitle}
                                    newTitle={newTitle}
                                    onAnimationComplete={onTitleAnimationComplete}
                                    disableShimmer
                                />
                            </div>
                            {threadMeta}
                        </div>
                    ) : (
                        <div
                            className={cn(
                                'flex items-center gap-4 transition-all duration-500 ease-out',
                                sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none'
                            )}
                        >
                            <h1 className="text-sm font-medium text-foreground">{t('app.name')}</h1>
                        </div>
                    )}
                </div>
            )}

            {/* Windows/Linux style - title on left, controls on right */}
            {!isMac && (
                <>
                    <div className="flex items-center justify-center gap-4 flex-1 min-w-0">
                        {displayThreadInfo ? (
                            <div data-capture-redact="center" className="min-w-0 overflow-hidden" style={centerMaxWidthStyle}>
                                <div
                                    className={cn(
                                        'min-w-0 transition-all duration-500 ease-out',
                                        sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none h-0'
                                    )}
                                >
                                    <ThreadTitle
                                        title={displayThreadInfo.title === 'New Chat' ? t('chat.newChat') : displayThreadInfo.title}
                                        isGenerating={isGeneratingTitle}
                                        newTitle={newTitle}
                                        onAnimationComplete={onTitleAnimationComplete}
                                        disableShimmer
                                    />
                                </div>
                                {threadMeta}
                            </div>
                        ) : (
                            <div
                                className={cn(
                                    'flex items-center gap-4 transition-all duration-500 ease-out',
                                    sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none'
                                )}
                            >
                                <h1 className="text-sm font-medium text-foreground">{t('app.name')}</h1>
                            </div>
                        )}
                    </div>

                    {/* Windows/Linux: show custom window controls. Under the
                        retro themes the fixed win98 cluster at the WINDOW's
                        top-right replaces this pane-anchored one (which a
                        full-row dock pushes to the window's left edge). */}
                    {!isWin98Theme && (
                        <div className="flex" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                            <button
                                onClick={handleMinimize}
                                className="flex items-center justify-center w-9 h-8 hover:bg-muted/60 transition-colors rounded"
                                title={t('titlebar.minimize')}
                            >
                                <Minus size={14} className="text-muted-foreground" />
                            </button>

                            <button
                                onClick={handleMaximize}
                                className="flex items-center justify-center w-9 h-8 hover:bg-muted/60 transition-colors rounded"
                                title={isMaximized ? t('titlebar.restore') : t('titlebar.maximize')}
                            >
                                {isMaximized ? (
                                    <Square size={11} className="text-muted-foreground" />
                                ) : (
                                    <Maximize2 size={12} className="text-muted-foreground" />
                                )}
                            </button>

                            <button
                                onClick={handleClose}
                                className="flex items-center justify-center w-9 h-8 hover:bg-destructive hover:text-destructive-foreground transition-colors rounded"
                                title={t('titlebar.close')}
                            >
                                <X size={14} />
                            </button>
                        </div>
                    )}
                </>
            )}

            {/* Agent Crew badge — lives here (out of the message column) so it never covers the
                first user message nor reserves an empty row in the conversation. Renders null when
                the active thread has no crew. inset-y-0 + items-center vertically centres the pill
                within the title bar regardless of its height. The right offset clears the floating
                artifact icon rail below (fixed right-3, ~36px wide → occupies ~rightGap 12–48): at
                right-14 (56px) the pill's right edge sits left of the rail's column, so neither the
                pill nor its right-aligned dropdown collide with that rail's top button. On
                Windows/Linux, offset further left of the window controls (3 × w-9 ≈ 108px). */}
            {activeThreadId && (
                <div
                    className={cn(
                        'z-10 flex items-center',
                        // Retro themes: the whole title band is WINDOW furniture — the
                        // breadcrumb is fixed-centered on the window (win98.css) and the
                        // min/max/close cluster is a fixed host at the window's top-right.
                        // The pill must be window-anchored too: pane-relative right-116px
                        // walked into the centered breadcrumb whenever the artifact dock
                        // squeezed the pane (user screenshot: "Crew" over "34 messages").
                        // Same fixed-inside-TitleBar pattern as .win98-window-title;
                        // h-[30px] centers it on the ~28px navy band like the controls.
                        isWin98Theme ? 'fixed top-0 h-[30px] z-[55]' : 'absolute inset-y-0',
                        // Second case: under the retro themes the top-right corner is not
                        // empty even on macOS — classic min/max/close occupy it, and
                        // ThreadResourcesButton ("Outputs & Sources") sits in its win98
                        // slot at right:66 +8px padding, i.e. 74–102px in from the edge.
                        // right-14 (56px) would swallow that slot; 116px clears it by
                        // ~14px. On plain Windows/Linux the offset clears the pane's
                        // window controls (3 × w-9 ≈ 108px).
                        isMac && !isWin98Theme ? 'right-14' : 'right-[116px]'
                    )}
                    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                    data-crew-pill
                    ref={crewPillRef}
                >
                    <AgentCrewPanel threadId={activeThreadId} />
                </div>
            )}
        </div>
    );
}

interface ThreadMetaSummaryProps {
    chatThreadInfo: ChatThreadInfo;
    align: 'center' | 'left';
    onOpenWorkspaceFolder: () => void;
    onOpenOutputsFolder: () => void;
}

function ThreadMetaSummary({ chatThreadInfo, align, onOpenWorkspaceFolder, onOpenOutputsFolder }: ThreadMetaSummaryProps) {
    const { t } = useI18n();
    const prefersReducedMotion = useReducedMotion();
    const [displayInfo, setDisplayInfo] = useState(chatThreadInfo);
    const [isSettling, setIsSettling] = useState(false);
    const identityRef = React.useRef(chatThreadInfo.threadId ?? chatThreadInfo.title);

    useEffect(() => {
        const nextIdentity = chatThreadInfo.threadId ?? chatThreadInfo.title;

        if (prefersReducedMotion || identityRef.current === nextIdentity) {
            identityRef.current = nextIdentity;
            setDisplayInfo(chatThreadInfo);
            setIsSettling(false);
            return;
        }

        identityRef.current = nextIdentity;
        setIsSettling(true);

        const swapTimer = window.setTimeout(() => {
            setDisplayInfo(chatThreadInfo);
            setIsSettling(false);
        }, 70);

        return () => window.clearTimeout(swapTimer);
    }, [chatThreadInfo, prefersReducedMotion]);

    const workspaceLabel = workspaceDisplayName({
        name: displayInfo.workspaceName,
        path: displayInfo.workspacePath,
        isSession: displayInfo.workspaceIsSession,
    });

    return (
        <div data-thread-breadcrumb="" className={cn('h-[18px] overflow-hidden', align === 'center' ? 'mx-auto w-[240px] max-w-full' : 'w-full min-w-0')}>
            <motion.div
                animate={prefersReducedMotion ? { opacity: 1 } : { opacity: isSettling ? 0.68 : 1, filter: isSettling ? 'blur(0.8px)' : 'blur(0px)' }}
                transition={prefersReducedMotion ? { duration: 0 } : { duration: 0.16, ease: [0.22, 1, 0.36, 1] }}
                className={cn(
                    'flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground will-change-[opacity,filter]',
                    align === 'center' ? 'justify-center' : 'justify-start'
                )}
            >
                {displayInfo.isIncognito && (
                    <TooltipProvider>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <motion.div className="flex items-center justify-center" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                                    <EyeOff size={12} className="text-primary" />
                                </motion.div>
                            </TooltipTrigger>
                            <TooltipContent>
                                <p>{t('chat.incognito.enabled')}</p>
                            </TooltipContent>
                        </Tooltip>
                    </TooltipProvider>
                )}
                <motion.span className="shrink-0 tabular-nums">
                    {displayInfo.messageCount} {t('chat.messages')}
                </motion.span>
                {displayInfo.workspaceName && (
                    <>
                        <motion.span className="shrink-0 text-muted-foreground/50">·</motion.span>
                        <motion.button
                            className="flex min-w-0 items-center gap-1 text-muted-foreground/80 transition-colors hover:text-foreground"
                            style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                            onClick={onOpenWorkspaceFolder}
                            title={
                                displayInfo.workspaceIsWorktree
                                    ? `${t('workspace.worktree.badge')} · ${displayInfo.workspacePath || ''}`
                                    : displayInfo.workspacePath || undefined
                            }
                        >
                            {displayInfo.workspaceIsWorktree ? (
                                <GitBranch size={10} className="shrink-0 text-primary/80" />
                            ) : (
                                <FolderOpen size={10} className="shrink-0" />
                            )}
                            <span className="max-w-[80px] truncate">{workspaceLabel}</span>
                        </motion.button>
                    </>
                )}
                {displayInfo.workspaceIsSession && displayInfo.workspacePath && (
                    <>
                        <motion.span className="shrink-0 text-muted-foreground/50">·</motion.span>
                        <TooltipProvider>
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <motion.button
                                        className="flex shrink-0 items-center gap-1 text-muted-foreground/80 transition-colors hover:text-foreground"
                                        style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                                        onClick={onOpenOutputsFolder}
                                    >
                                        <Package size={10} className="shrink-0" />
                                        <span>{t('workspace.outputs.label')}</span>
                                    </motion.button>
                                </TooltipTrigger>
                                <TooltipContent>
                                    <p>{t('workspace.outputs.tooltip')}</p>
                                </TooltipContent>
                            </Tooltip>
                        </TooltipProvider>
                    </>
                )}
            </motion.div>
        </div>
    );
}
