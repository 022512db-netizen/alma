import * as React from 'react';
import i18n from '@/lib/i18n';
import { useNavigate, useLocation } from 'react-router-dom';
import { TitleBar } from '@/components/TitleBar';
import { Win98WindowControls } from '@/components/Win98WindowControls';
import { WindowControls } from '@/components/WindowControls';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { HistoryNavButtons } from '@/components/HistoryNav';
import { PanelLeftDashed, SquarePen, Search as SearchIcon } from 'lucide-react';
import { useI18n, useSettings, useThreads } from '@/hooks';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';
import { ModelWithProvider } from '@/services';
import { keybindingManager } from '@/lib/keybindings';
import { getPlatformDefaultKeybindings, keybindingsForKeyboard } from '@/lib/settings';
import { useCallback, useEffect, useMemo, useState, useRef } from 'react';
import { CommandPalette } from '@/components/CommandPalette';
import { useReveal } from '@/contexts/useRevealContext';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { useUnreadThreads } from '@/contexts/useUnreadThreads';
import { cn } from '@/lib/utils';
import { filePartsToAttachments } from '@/lib/attachmentUtils';
import type { FileUIPart } from 'ai';
import { ToolModelReminder } from '@/components/ToolModelReminder';
import { Snowfall } from '@/components/ChristmasEffects';
import { resolveChromeActionsLeft } from '@/components/layoutChromeGeometry';
import { startHerdrNotifier } from '@/lib/herdr/notifier';

interface ChatThreadInfo {
    threadId?: string;
    title: string;
    messageCount: number;
    selectedModel?: string;
    models: Array<ModelWithProvider>;
    isLoading: boolean;
    isIncognito?: boolean;
    workspaceName?: string | null;
    workspacePath?: string | null;
    onModelChange?: (modelId: string) => void;
    onRefreshModels?: () => void;
}

interface LayoutProps {
    children: React.ReactNode;
    chatThreadInfo?: ChatThreadInfo;
    showBottomShadow?: boolean;
    rightPanel?: React.ReactNode;
}

// Memoized on purpose: ChatLayout re-renders on every streaming delta flush
// (its `currentThread` state changes identity), and this chrome — title bar,
// nav buttons, window controls, command palette — has nothing to do with the
// message stream. ChatLayout keeps every prop it passes here referentially
// stable across flushes (see ChatSlot there), so the bail-out actually holds.
export const Layout = React.memo(function Layout({ children, chatThreadInfo, showBottomShadow = false, rightPanel }: LayoutProps) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const location = useLocation();
    const { settings, updateSettings } = useSettings();
    const { threads, generatingTitleThreadIds, titleGeneratedMap, clearTitleGenerated } = useThreads();
    const { collapsed: sidebarCollapsed, toggleCollapsed: toggleSidebar, width: sidebarWidth, isResizing } = useSidebarContext();
    // When the right dock covers the full content area, the 10px content
    // gutter would survive as a bare slit between the main sidebar and the
    // dock — drop it so the dock sits flush.
    // The 10px is NOT a decorative gutter: the sidebar CARD renders m-2.5
    // INSIDE a layer that is only `sidebarWidth` wide, so the card's visual
    // right edge sits at sidebarWidth + 10 (the layer's clipPath reserves a
    // negative right inset exactly for this overhang). Dropping the 10 for
    // "flush" states therefore started the content row 10px INSIDE the card —
    // the focus-mode dock visibly covered the sidebar's right edge (user's
    // DevTools screenshot: layer 231px, card m-2.5 + width 231px). The row
    // must ALWAYS start at the card's true edge; the dock reaches flush by
    // sizing itself to the full row (see ArtifactSidebar), not by the row
    // eating the card's margin.
    // Focus-mode dock covers the whole content row, so the row's 500ms
    // margin transition has nothing visible to animate — and a CSS transition
    // interrupted around a native <webview> resize can wedge mid-flight,
    // leaving the row parked at an intermediate margin (user report: maximized
    // window + collapse sidebar → a permanent dead strip on the left that only
    // an OS un-maximize/re-maximize clears). While the dock is flush, snap.
    const { isOpen: dockOpen, isFocusMode: dockFocusMode } = useArtifactWorkspaceContext();
    const dockFlush = dockOpen && dockFocusMode;
    const { unreadCount } = useUnreadThreads();
    const [searchOpen, setSearchOpen] = useState(false);
    const [toolModelReminderDismissed, setToolModelReminderDismissed] = useState(false);
    const { buttonsVisible, contentVisible, fadeDuration, immediate } = useReveal();

    // Use ref to store threads to avoid re-running useEffect on every threads update
    // This prevents excessive re-renders during message generation
    const threadsRef = useRef(threads);
    threadsRef.current = threads;

    // Extract current thread ID from URL
    const currentThreadId = location.pathname.startsWith('/chat/') ? location.pathname.replace('/chat/', '') : null;

    // Listen for navigation events from quick chat
    useEffect(() => {
        const handleNavigateToThread = (
            _: unknown,
            navigateThreadId: string,
            options?: { selectedMCPServers?: string[]; selectedTools?: string[] | '__auto__' }
        ) => {
            if (navigateThreadId) {
                // Store pending state for Chat.tsx to pick up
                if (options) {
                    // eslint-disable-next-line @typescript-eslint/no-explicit-any
                    (window as any).__pendingThreadState = {
                        threadId: navigateThreadId,
                        selectedMCPServers: options.selectedMCPServers,
                        selectedTools: options.selectedTools,
                    };
                }
                navigate(`/chat/${navigateThreadId}`);
            }
        };

        if (window.ipcRenderer) {
            window.ipcRenderer.on('navigate-to-thread', handleNavigateToThread);
            return () => {
                window.ipcRenderer.off('navigate-to-thread', handleNavigateToThread);
            };
        }
    }, [navigate]);

    // Herdr agents that ask or finish show a toast; clicking it opens the agent.
    useEffect(() => {
        startHerdrNotifier();
        if (!window.ipcRenderer) return;
        const open = (_: unknown, path: string) => typeof path === 'string' && path.startsWith('/agents/') && navigate(path);
        window.ipcRenderer.on('navigate-to-path', open);
        return () => {
            window.ipcRenderer.off('navigate-to-path', open);
        };
    }, [navigate]);

    // Annotate-to-edit: the image lightbox uploaded an annotated PNG and asks the main window to
    // drop it into the thread composer + send (Agent runs `alma image edit`). Stash an attachment
    // draft for Chat.tsx to fire, navigate to the thread, and signal an already-open Chat.
    useEffect(() => {
        const handleEditImage = (_: unknown, params: { threadId: string; imageUrl: string; mediaType: string; instruction: string }) => {
            if (!params?.threadId || !params.imageUrl) return;
            const attachments = filePartsToAttachments([
                { type: 'file', url: params.imageUrl, mediaType: params.mediaType || 'image/png', filename: 'annotated-edit.png' } as FileUIPart,
            ]);
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            (window as any).__pendingEditImageSubmit = { threadId: params.threadId, content: params.instruction || '', attachments };
            navigate(`/chat/${params.threadId}`);
            // If Chat is already mounted on this thread, navigation is a no-op — nudge it directly.
            window.dispatchEvent(new CustomEvent('alma:edit-image-submit'));
        };
        if (window.ipcRenderer) {
            window.ipcRenderer.on('lightbox-edit-image', handleEditImage);
            return () => {
                window.ipcRenderer.off('lightbox-edit-image', handleEditImage);
            };
        }
    }, [navigate]);

    const handleWriteClick = useCallback(() => {
        // Land on the new-chat hero ("What's on your mind?") instead of
        // pre-creating an empty thread. The hero seeds the thread on submit.
        navigate('/');
        // Refocus the hero input even when already on '/' (route doesn't change).
        window.dispatchEvent(new Event('app:focusNewChatHero'));
    }, [navigate]);

    const { platform, isMac, isIOS } = usePlatformContext();
    const isWin98Theme = useIsWin98Theme();

    useEffect(() => {
        // On macOS, convert any Ctrl+ keybindings to Cmd+ (except for keybindings without modifiers like 'Enter')
        if (platform === 'darwin' && settings?.keybindings) {
            const platformDefaults = getPlatformDefaultKeybindings(platform);
            const updatedKeybindings = { ...settings.keybindings };
            let needsUpdate = false;

            for (const key of Object.keys(platformDefaults) as Array<keyof typeof platformDefaults>) {
                const currentValue = settings.keybindings[key];
                // If current value uses Ctrl+ and platform default uses Cmd+, update it
                if (currentValue?.startsWith('Ctrl+') && platformDefaults[key]?.startsWith('Cmd+')) {
                    updatedKeybindings[key] = currentValue.replace('Ctrl+', 'Cmd+');
                    needsUpdate = true;
                }
            }

            if (needsUpdate) {
                updateSettings({ keybindings: updatedKeybindings });
            }
        }
    }, [platform, settings?.keybindings, updateSettings]);

    useEffect(() => {
        // Listen for new chat thread shortcut
        const handleNewChatThread = () => {
            handleWriteClick();
        };

        const handleOpenSearchModal = () => {
            setSearchOpen(true);
        };

        const handleOpenSettings = () => {
            if (window.settingsWindow) {
                window.settingsWindow.open().catch(console.error);
            }
        };

        const handleToggleSidebar = () => {
            toggleSidebar();
        };

        window.addEventListener('app:newChatThread', handleNewChatThread);
        window.addEventListener('app:openSearchModal', handleOpenSearchModal);
        window.addEventListener('app:openSettings', handleOpenSettings);
        window.addEventListener('app:toggleSidebar', handleToggleSidebar);

        return () => {
            window.removeEventListener('app:newChatThread', handleNewChatThread);
            window.removeEventListener('app:openSearchModal', handleOpenSearchModal);
            window.removeEventListener('app:openSettings', handleOpenSettings);
            window.removeEventListener('app:toggleSidebar', handleToggleSidebar);
        };
    }, [handleWriteClick, toggleSidebar]);

    // Handle thread navigation shortcuts (Ctrl+Tab / Ctrl+Shift+Tab)
    // Using threadsRef to avoid re-running this effect on every threads update
    useEffect(() => {
        const navigateToThread = (direction: 'next' | 'previous') => {
            const currentThreads = threadsRef.current;
            if (currentThreads.length === 0) return;

            // If not on a chat page, navigate to the first thread
            if (!currentThreadId) {
                navigate(`/chat/${currentThreads[0].id}`);
                return;
            }

            // Find current thread index
            const currentIndex = currentThreads.findIndex(t => t.id === currentThreadId);
            if (currentIndex === -1) {
                // Current thread not found, navigate to first thread
                navigate(`/chat/${currentThreads[0].id}`);
                return;
            }

            // Calculate next index with wrap-around
            let nextIndex: number;
            if (direction === 'next') {
                nextIndex = (currentIndex + 1) % currentThreads.length;
            } else {
                nextIndex = (currentIndex - 1 + currentThreads.length) % currentThreads.length;
            }

            navigate(`/chat/${currentThreads[nextIndex].id}`);
        };

        const handleNextThread = () => navigateToThread('next');
        const handlePreviousThread = () => navigateToThread('previous');

        window.addEventListener('app:nextThread', handleNextThread);
        window.addEventListener('app:previousThread', handlePreviousThread);

        return () => {
            window.removeEventListener('app:nextThread', handleNextThread);
            window.removeEventListener('app:previousThread', handlePreviousThread);
        };
    }, [currentThreadId, navigate]);

    // The bindings as this keyboard presses them: a remote computer's window
    // reads its host's settings, whose Ctrl+ defaults a Mac presses with ⌘.
    const keybindings = useMemo(() => (settings?.keybindings ? keybindingsForKeyboard(settings.keybindings, platform) : undefined), [settings?.keybindings, platform]);

    // Initialize and update keybindings when settings change
    useEffect(() => {
        if (settings?.keybindings && keybindings) {
            keybindingManager.updateFromSettings(keybindings, { whisperEnabled: settings.whisper?.enabled });

            // Initialize or update quick chat shortcut
            if (window.quickChatWindow) {
                const shortcut = settings.keybindings.quickChat;
                window.quickChatWindow.initializeShortcut(shortcut).catch(error => {
                    console.error('Failed to initialize quick chat shortcut:', error);
                });
            }
        }
    }, [settings?.keybindings, keybindings, settings?.whisper?.enabled]);

    return (
        <div className={cn('app-window-shell h-screen bg-transparent flex relative overflow-hidden', isMac && 'rounded-[var(--window-radius)]')}>
            {/* win98 window controls: fixed at the WINDOW's top-right (renders
                nothing under other themes). Mounted at root so no transformed
                ancestor hijacks the fixed positioning. All desktop platforms:
                on Windows/Linux the TitleBar cluster is right-aligned inside
                the MAIN PANE, so a focus-mode dock that takes the full row
                squeezed it to the window's top-LEFT (user report, win98 +
                Tools panel) — the theme's controls need a window anchor there
                too, and TitleBar hides its own cluster while win98 is active. */}
            {!isIOS && platform !== 'connected' && (
                <div className="win98-controls-host" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <Win98WindowControls />
                </div>
            )}
            {/* Background layer for transparent windows */}
            <div className={cn('absolute inset-0 bg-background', isMac && 'rounded-[var(--window-radius)]')} />

            {/* Main content area: titlebar above (without control buttons), content below */}
            <div
                className={cn('flex-1 flex flex-col min-w-0 relative z-10', !isResizing && !dockFlush && 'transition-all duration-500 ease-in-out')}
                // On phones the sidebar overlays as a drawer; content never shifts.
                // win98: the pane sits flush against the sidebar divider — the
                // 10px gutter is a floating-card allowance that would otherwise
                // leave an asymmetric dead band on the left of the content.
                style={{ marginLeft: isIOS || sidebarCollapsed ? 0 : sidebarWidth + (isWin98Theme ? 0 : 10) }}
            >
                <div
                    className={cn(
                        // main-titlebar-frame: themed hook — the win98 theme
                        // stretches this strip to the window edges (win98.css)
                        'main-titlebar-frame overflow-hidden relative ml-2 mr-2 ease-out',
                        // Phone: no thread open → no title to show; collapse the
                        // strip instead of leaving a 48px blank band. The fixed
                        // nav buttons live in the safe-area row already.
                        isIOS && !chatThreadInfo ? 'h-0' : 'h-12',
                        !immediate && 'transition-opacity',
                        contentVisible ? 'opacity-100' : 'opacity-0'
                    )}
                    style={{ transitionDuration: immediate ? '0ms' : `${fadeDuration}ms` }}
                >
                    <div className="absolute inset-0 -bottom-2">
                        <TitleBar
                            chatThreadInfo={
                                chatThreadInfo && currentThreadId
                                    ? {
                                          ...chatThreadInfo,
                                          title: threads.find(t => t.id === currentThreadId)?.title ?? chatThreadInfo.title,
                                      }
                                    : chatThreadInfo
                            }
                            activeThreadId={currentThreadId}
                            isGeneratingTitle={currentThreadId ? generatingTitleThreadIds.has(currentThreadId) : false}
                            newTitle={currentThreadId ? titleGeneratedMap.get(currentThreadId) : undefined}
                            onTitleAnimationComplete={currentThreadId ? () => clearTitleGenerated(currentThreadId) : undefined}
                            showBottomShadow={showBottomShadow}
                            sidebarCollapsed={sidebarCollapsed}
                        />
                    </div>
                </div>
                <div
                    className={cn('flex-1 overflow-hidden min-w-0 ease-out', !immediate && 'transition-opacity', contentVisible ? 'opacity-100' : 'opacity-0')}
                    style={{ transitionDuration: immediate ? '0ms' : `${fadeDuration}ms` }}
                >
                    {children}
                </div>
            </div>

            {/* Right panel (e.g., Artifacts) - renders from top of window */}
            <div className="relative z-10 h-screen flex">{rightPanel}</div>

            {/* Windows/Linux window controls: fixed at the WINDOW's top-right,
                above the artifact dock (z-100 > the dock's z-10). They used to be
                pane-anchored inside TitleBar, so a dock taking the full row (focus
                mode) slid them under the dock's tab strip — visible but dead to
                clicks (user report; same failure the win98 cluster fixed earlier).
                The dock header reserves this corner via padding (ArtifactSidebar). */}
            {!isMac && !isIOS && platform !== 'connected' && !isWin98Theme && (
                <div
                    className={cn(
                        'fixed top-1.5 right-2 flex items-center z-[100] pointer-events-none ease-out',
                        !immediate && 'transition-opacity',
                        buttonsVisible ? 'opacity-100' : 'opacity-0'
                    )}
                    style={{ transitionDuration: immediate ? '0ms' : `${fadeDuration}ms` }}
                >
                    <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                        <WindowControls />
                    </div>
                </div>
            )}

            {/* Window controls fixed at top-left corner - macOS only (Windows/Linux has controls in TitleBar) */}
            {isMac && (
                <div
                    className={cn(
                        'fixed top-1 left-2 h-12 flex items-center px-3 z-[100] pointer-events-none ease-out',
                        !immediate && 'transition-opacity',
                        buttonsVisible ? 'opacity-100' : 'opacity-0'
                    )}
                    style={{ transitionDuration: immediate ? '0ms' : `${fadeDuration}ms` }}
                >
                    <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                        <WindowControls />
                    </div>
                </div>
            )}

            {/* Independent collapse and compose buttons, can transition smoothly between two positions */}
            <div
                className={cn(
                    'fixed h-12 flex items-center gap-1 z-[100] pointer-events-none ease-out',
                    !immediate && 'transition-opacity',
                    !isResizing && 'transition-all duration-500 ease-in-out',
                    buttonsVisible ? 'opacity-100' : 'opacity-0'
                )}
                style={{
                    top: isIOS ? 'max(4px, env(safe-area-inset-top))' : '4px',
                    // Phone: a nav-bar row — drawer button left, actions right.
                    // Expanded desktop: offset chosen so the compose button's right edge lines up
                    // with the sidebar cards' right edge below it at every UI font size.
                    left: resolveChromeActionsLeft({
                        isIOS,
                        isMac,
                        isRetroTheme: isWin98Theme,
                        sidebarCollapsed,
                        sidebarWidth,
                    }),
                    right: isIOS ? '0px' : undefined,
                    paddingLeft: '8px',
                    paddingRight: '8px',
                    transitionDuration: immediate ? '0ms' : `${fadeDuration}ms`,
                }}
                data-layout-chrome-actions=""
            >
                <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <Button
                                variant="ghost"
                                size="sm"
                                onClick={toggleSidebar}
                                className={cn(
                                    'relative p-0 transition-opacity duration-200',
                                    isIOS ? 'h-11 w-11 opacity-80 active:opacity-50' : 'h-7 w-7 opacity-60 hover:opacity-100'
                                )}
                                title={sidebarCollapsed ? t('sidebar.expand') : t('sidebar.collapse')}
                            >
                                <PanelLeftDashed
                                    size={isIOS ? 20 : 14}
                                    className={`transition-transform duration-300 ${sidebarCollapsed ? 'rotate-180' : ''}`}
                                />
                                {sidebarCollapsed && unreadCount > 0 && (
                                    <span className="absolute -right-0.5 -top-0.5 w-2 h-2 rounded-full bg-sky-400/70 ring-2 ring-background" />
                                )}
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent side="bottom">{sidebarCollapsed ? t('sidebar.expand') : t('sidebar.collapse')}</TooltipContent>
                    </Tooltip>
                </div>
                {/* Phone nav bar: push the actions to the trailing edge */}
                {isIOS && <div className="flex-1" />}
                {!isIOS && (
                    <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    onClick={() => setSearchOpen(true)}
                                    className={cn(
                                        'p-0 transition-opacity duration-200',
                                        isIOS ? 'h-11 w-11 opacity-80 active:opacity-50' : 'h-7 w-7 opacity-60 hover:opacity-100'
                                    )}
                                    title={i18n.t('common.search')}
                                >
                                    <SearchIcon size={isIOS ? 20 : 14} />
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent side="bottom">{i18n.t('common.searchThreads')}</TooltipContent>
                        </Tooltip>
                    </div>
                )}
                <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <Button
                                variant="ghost"
                                size="sm"
                                onClick={handleWriteClick}
                                className={cn(
                                    'p-0 transition-opacity duration-200',
                                    isIOS ? 'h-11 w-11 opacity-80 active:opacity-50' : 'h-7 w-7 opacity-60 hover:opacity-100'
                                )}
                            >
                                <SquarePen size={isIOS ? 20 : 14} />
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent side="bottom">
                            <div className="flex items-center gap-2">
                                <span>{t('chat.newChat')}</span>
                                <span className="text-muted-foreground bg-muted/50 px-1.5 py-0.5 rounded text-ui-2xs font-mono">
                                    {keybindings?.newChatThread}
                                </span>
                            </div>
                        </TooltipContent>
                    </Tooltip>
                </div>
                {/* Browser-style ← → over the content pane. ml-4 puts the
                    back button a few px past the sidebar card's right edge
                    so its hover disc never straddles the card corner, and
                    the pair reads as the pane's own control, not a fourth
                    sidebar action; the phone nav bar has its own back. */}
                {!isIOS && (
                    <div className="pointer-events-auto ml-4" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                        <HistoryNavButtons threads={threads} shortcuts={{ back: keybindings?.goBack, forward: keybindings?.goForward }} />
                    </div>
                )}
            </div>

            {/* Command palette */}
            <CommandPalette open={searchOpen} onOpenChange={setSearchOpen} />

            {/* Tool model reminder - only show in Chat pages */}
            {chatThreadInfo && !toolModelReminderDismissed && !isIOS && (
                <ToolModelReminder
                    onConfigure={() => {
                        if (window.settingsWindow) {
                            window.settingsWindow.open('general');
                        }
                    }}
                    onDismiss={() => setToolModelReminderDismissed(true)}
                />
            )}

            {/* Christmas snowfall effect */}
            <Snowfall />
        </div>
    );
});
