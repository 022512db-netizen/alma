import { memo, useCallback, useMemo, useRef, useEffect, useLayoutEffect, useState } from 'react';
import i18n from '@/lib/i18n';
import { useParams } from 'react-router-dom';
import useSWR from 'swr';
import { motion } from 'framer-motion';
import { atom, useAtomValue, useSetAtom, useStore } from 'jotai';
import { MentionInspector } from './MentionInspector';
import { mentionPageVisibleAtom } from '@/atoms/references';
import {
    X,
    FolderTree,
    Terminal,
    Globe,
    GripVertical,
    GitCommitHorizontal,
    FileDiff,
    Wrench,
    PanelLeftOpen,
    Loader2,
    AtSign,
    Ellipsis,
    Pin,
    PinOff,
} from 'lucide-react';
import { cn } from '@/lib/utils';
import { windowChromeRightPadding } from '@/lib/windowChrome';
import { agentBrowsingWorkspacesAtom, browserTabsAtom, openUrlForAgent, openUrlForBackgroundAgent, withAgentBrowsingWorkspace } from '@/atoms/browserTabs';
import { Tooltip, TooltipTrigger, TooltipContent } from '@/components/ui/tooltip';
import { Popover, PopoverTrigger, PopoverContent } from '@/components/ui/popover';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { useArtifactPanelContext } from '@/contexts/useArtifactPanelContext';
import { dockManualMaxWidth, resolveDockWidth, windowWidthForDockOpen } from './dockGeometry';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { chatApiClient } from '@/services/chatApiClient';
import { FileExplorer } from './files/FileExplorer';
import { clampExplorerWidth, EXPLORER_DEFAULT_WIDTH } from './files/explorerGeometry';
import { onLayoutReset } from '@/lib/layoutReset';
import { FilePreview } from './files/FilePreview';
import { TerminalContainer } from './terminal/TerminalContainer';
import { PreviewContainer } from './preview/PreviewContainer';
import { BackgroundAgentBrowsers } from './preview/BackgroundAgentBrowsers';
import { GitPanel } from './git/GitPanel';
import { WorkspaceDiffViewer } from './git/WorkspaceDiffViewer';
import { ToolRunsPanel } from '@/components/tools';
import { ARTIFACT_PANEL_DEFAULTS } from '@/types/artifact';
import { GitStatus } from '@/types/git';
import { ThreadFileChange } from '@/types';

// Note: every artifact-sidebar tab is backed by REST/WS endpoints on the
// alma backend (terminal via /ws/terminal/:id, commit via workspaceApiClient,
// etc.). On iOS the renderer points at a remote alma backend (e.g. the
// user's Mac), so these tabs work as a thin remote-control client.
const allTabs = [
    { id: 'files' as const, labelKey: 'artifactsUi.tabFiles', icon: FolderTree },
    { id: 'diff' as const, labelKey: 'artifactsUi.tabChanges', icon: FileDiff },
    { id: 'commit' as const, labelKey: 'artifactsUi.tabCommit', icon: GitCommitHorizontal },
    { id: 'terminal' as const, labelKey: 'artifactsUi.tabTerminal', icon: Terminal },
    { id: 'preview' as const, labelKey: 'artifactsUi.tabBrowser', icon: Globe },
    { id: 'tools' as const, labelKey: 'artifactsUi.tabTools', icon: Wrench },
    // Only present while the composer has something attached — see mentionPageVisibleAtom.
    { id: 'mentions' as const, labelKey: 'mentions.tab', icon: AtSign },
];

// One geometry for the real tab buttons and both measuring probes: the fold
// count is only right if what is measured is what is drawn.
const TAB_BUTTON_CLASS = 'relative flex items-center gap-1.5 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap';

// The floating icon rail is pinned (always shown) unless the person unpins it; unpinned it
// folds into a thin handle at the window edge and slides in on hover (tester request: a rail
// that is always there is one more thing on screen). A chrome preference, so global rather
// than per-workspace like the dock state above.
const RAIL_PINNED_STORAGE_KEY = 'alma:artifact-rail-pinned';
const readRailPinned = (): boolean => {
    try {
        return localStorage.getItem(RAIL_PINNED_STORAGE_KEY) !== 'false';
    } catch {
        return true;
    }
};
const writeRailPinned = (pinned: boolean) => {
    try {
        localStorage.setItem(RAIL_PINNED_STORAGE_KEY, pinned ? 'true' : 'false');
    } catch {
        // Storage unavailable: the choice lasts for this window only.
    }
};
const RAIL_PEEK_LINGER_MS = 350;

const ANIMATION_DURATION = 300; // ms
const CONTENT_RENDER_DELAY = 50; // ms - delay before rendering content to let animation start smoothly

export const ArtifactSidebar = memo(function ArtifactSidebar() {
    const { threadId: urlThreadId } = useParams<{ threadId: string }>();
    const {
        isOpen,
        setIsOpen,
        width,
        setWidth,
        isResizing,
        setIsResizing,
        resetWidth,
        activeTab,
        setActiveTab,
        workspaceId,
        selectedFilePath,
        previewServer,
        threadId,
        explorerCollapsed,
        setExplorerCollapsed,
        initWorkspace,
        isFocusMode,
        pinnedThreadIds,
        setSidebarPinned,
    } = useArtifactWorkspaceContext();
    // The dock is pinned to the thread on screen (the URL's), not the one the
    // context happens to be bound to.
    const dockPinned = !!urlThreadId && pinnedThreadIds.includes(urlThreadId);
    const { isOpen: artifactPanelOpen, width: artifactPanelWidth, artifacts } = useArtifactPanelContext();
    const { collapsed: sidebarCollapsed, width: mainSidebarWidth } = useSidebarContext();
    const isWin98Theme = useIsWin98Theme();
    const { platform, windowControlsHidden } = usePlatformContext();
    // Phone: the artifact dock is a desktop workspace surface (files / git /
    // terminal / browser). Its floating rail would sit over the message
    // column at thumb height; the phone opens artifacts inline instead.
    const isPhone = platform === 'ios';
    // The `@` page is not a fixture: it exists only while the composer has
    // something attached, and leaves with it. A permanent tab would claim there
    // is always something to inspect.
    const mentionPageVisible = useAtomValue(mentionPageVisibleAtom);
    const tabs = useMemo(() => (mentionPageVisible ? allTabs : allTabs.filter(t => t.id !== 'mentions')), [mentionPageVisible]);

    // Agent-driven "open a new tab": main pushes iab:open-tab when the agent
    // starts browsing with no in-app browser open, or when the bound tab is the
    // user's own page. We add an agent tab that loads the URL (its <webview>
    // mounting rebinds it to CDP, which is what unblocks the agent's pending
    // navigate in the main process). The dock is never opened for it: with the
    // dock closed the page shows in the floating PIP, with the dock open on
    // another tab it switches to the Browser; when the user is reading a page
    // there, the agent's tab lands behind it and nothing on screen moves.
    const setBrowserTabs = useSetAtom(browserTabsAtom);
    const setAgentBrowsingWorkspaces = useSetAtom(agentBrowsingWorkspacesAtom);
    // "Is the user reading the browser right now?" — only then does the agent
    // tab stay behind. A page left in a closed sidebar is not being read, and
    // a hidden browser panel never binds its tabs, so the agent would wait on
    // nothing. Read through a ref so the IPC subscription is not re-armed on
    // every open/close.
    const browserReadingRef = useRef(false);
    browserReadingRef.current = isOpen && activeTab === 'preview';
    const isOpenRef = useRef(isOpen);
    isOpenRef.current = isOpen;
    const ensureWorkspaceBoundRef = useRef<() => Promise<void>>(async () => {});
    useEffect(() => {
        const iab = (
            window as unknown as {
                almaIab?: {
                    onOpenTab?: (cb: (p: { workspaceId: string | null; url: string; threadId?: string | null; envId?: string | null }) => void) => () => void;
                };
            }
        ).almaIab;
        if (!iab?.onOpenTab) return;
        return iab.onOpenTab(({ workspaceId: pushedWs, url, threadId: pushedThreadId, envId }) => {
            // The thread on screen is foreground even when the sidebar has not
            // bound its workspace yet (a fresh chat's workspace is provisioned by
            // its first turn). Parking that tab in the background would hand it
            // to the sidebar a moment later and destroy the page the agent is
            // reading ("Object has been destroyed").
            const onScreen = !!pushedThreadId && pushedThreadId === urlThreadId;
            // A background thread must not hijack the sidebar the user is
            // viewing: its agent tab opens in that thread's own browser, kept
            // alive off-stage by BackgroundAgentBrowsers (main shows the PIP).
            if (pushedWs && pushedWs !== workspaceId && !onScreen) {
                setBrowserTabs(prev => ({ ...prev, [pushedWs]: openUrlForBackgroundAgent(prev[pushedWs], url, envId ?? undefined) }));
                setAgentBrowsingWorkspaces(list => withAgentBrowsingWorkspace(list, pushedWs));
                return;
            }
            const key = pushedWs || workspaceId || '__none__';
            let background = false;
            setBrowserTabs(prev => {
                const next = openUrlForAgent(prev[key], url, { userReading: browserReadingRef.current, envId: envId ?? undefined });
                background = next.background;
                return { ...prev, [key]: next.state };
            });
            if (background) return;
            // A closed dock stays closed: the tab loads in the keep-alive host
            // and main shows the floating PIP; the user opens the browser by
            // expanding the PIP or opening the dock. Only a dock already open
            // on another tab switches to the Browser.
            if (!isOpenRef.current) {
                // The host mounts once the thread's workspace is bound; don't
                // leave that to the dock opening.
                if (key !== workspaceId) void ensureWorkspaceBoundRef.current();
                return;
            }
            setActiveTab('preview');
        });
    }, [workspaceId, urlThreadId, setBrowserTabs, setActiveTab, setAgentBrowsingWorkspaces]);

    // The floating PIP was expanded: main navigated to the agent's thread, and
    // that thread's browser opens in the sidebar once its workspace is bound
    // (the thread switch closes the dock first, so this waits for the bind).
    const [revealWorkspaceId, setRevealWorkspaceId] = useState<string | null>(null);
    useEffect(() => {
        const iab = (window as unknown as { almaIab?: { onRevealBrowser?: (cb: (p: { workspaceId: string }) => void) => () => void } }).almaIab;
        return iab?.onRevealBrowser?.(({ workspaceId: ws }) => setRevealWorkspaceId(ws));
    }, []);
    useEffect(() => {
        if (!revealWorkspaceId || revealWorkspaceId !== workspaceId) return;
        setRevealWorkspaceId(null);
        setIsOpen(true);
        setActiveTab('preview');
    }, [revealWorkspaceId, workspaceId, setIsOpen, setActiveTab]);

    // Leaving a workspace whose agent has a tab: keep that tab alive in the
    // background so the agent's browsing survives the user switching threads.
    const browserTabsStore = useStore();
    const prevWorkspaceIdRef = useRef(workspaceId);
    useEffect(() => {
        const prev = prevWorkspaceIdRef.current;
        prevWorkspaceIdRef.current = workspaceId;
        if (!prev || prev === workspaceId) return;
        if (!browserTabsStore.get(browserTabsAtom)[prev]?.agentTabId) return;
        setAgentBrowsingWorkspaces(list => withAgentBrowsingWorkspace(list, prev));
    }, [workspaceId, browserTabsStore, setAgentBrowsingWorkspaces]);

    // Whether this workspace has any live browser tabs. Derived through a
    // per-workspace selector atom so tab patches (title/loading churn while a
    // page loads) don't re-render the whole sidebar — only the boolean flip does.
    const hasBrowserTabs = useAtomValue(useMemo(() => atom(get => (get(browserTabsAtom)[workspaceId || '__none__']?.tabs.length ?? 0) > 0), [workspaceId]));
    const artifactPanelOccupiedWidth = artifactPanelOpen && artifacts.length > 0 ? artifactPanelWidth : 0;

    // Fetch git status to show badge on Commit tab
    const { data: gitStatus } = useSWR<GitStatus>(
        isOpen && workspaceId ? ['git-status-badge', workspaceId] : null,
        () => workspaceApiClient.getGitStatus(workspaceId!),
        {
            revalidateOnFocus: false,
            refreshInterval: () => (document.visibilityState === 'visible' ? 10_000 : 0),
        }
    );

    // Fetch thread file writes to show badge on Diff tab
    const { data: fileWritesData } = useSWR<{ fileWrites: ThreadFileChange[] }>(
        isOpen && threadId ? ['thread-file-writes-badge', threadId] : null,
        () => chatApiClient.getThreadFileWrites(threadId!),
        {
            revalidateOnFocus: false,
            refreshInterval: () => (document.visibilityState === 'visible' ? 10_000 : 0),
        }
    );

    // Count uncommitted changes (staged + unstaged + untracked)
    const uncommittedCount = (gitStatus?.staged?.length ?? 0) + (gitStatus?.unstaged?.length ?? 0);
    // Count files written by AI in this thread
    const fileWritesCount = fileWritesData?.fileWrites?.length ?? 0;

    // Icon, label and count badge of one tab. Shared by the strip, the probes
    // and the fold menu so all three agree on width. Compact mode moves the
    // label into a tooltip and grows the icon a step so the target stays
    // legible.
    const renderTabBody = (tab: (typeof allTabs)[number], compact: boolean) => {
        const Icon = tab.icon;
        const hasUncommittedChanges = tab.id === 'commit' && uncommittedCount > 0;
        const hasFileWrites = tab.id === 'diff' && fileWritesCount > 0;
        return (
            <>
                <Icon className={compact ? 'size-4' : 'size-3.5'} />
                {!compact && i18n.t(tab.labelKey)}
                {hasUncommittedChanges && (
                    <span className="min-w-4 h-4 px-1 flex items-center justify-center rounded-full bg-primary text-primary-foreground text-[10px] leading-none font-medium">
                        {uncommittedCount > 99 ? '99+' : uncommittedCount}
                    </span>
                )}
                {hasFileWrites && (
                    <span className="min-w-4 h-4 px-1 flex items-center justify-center rounded-full bg-muted-foreground/80 text-background text-[10px] leading-none font-medium">
                        {fileWritesCount > 99 ? '99+' : fileWritesCount}
                    </span>
                )}
            </>
        );
    };

    const resizeRef = useRef<HTMLDivElement>(null);
    const containerRef = useRef<HTMLDivElement>(null);
    const floatingBarRef = useRef<HTMLDivElement>(null);
    const rafRef = useRef<number | null>(null);
    const pendingWidthRef = useRef<number | null>(null);
    // Width captured at drag start — lets the resize effect avoid depending on `width` (so the
    // per-frame setWidth below doesn't re-run the effect and churn listeners / recompute snap state).
    const resizeStartWidthRef = useRef(width);

    // Explorer panel resize state
    const [explorerWidth, setExplorerWidth] = useState(EXPLORER_DEFAULT_WIDTH);
    const [isExplorerResizing, setIsExplorerResizing] = useState(false);
    const explorerRef = useRef<HTMLDivElement>(null);
    const explorerStartXRef = useRef(0);
    const explorerStartWidthRef = useRef(0);
    // The explorer width is not persisted, so a whole-layout reset has to
    // reach it through the event rather than through settings.
    useEffect(() => onLayoutReset(() => setExplorerWidth(EXPLORER_DEFAULT_WIDTH)), []);

    // Track mounted state for animation
    const [isContentVisible, setIsContentVisible] = useState(isOpen);

    // Track window width reactively so we can clamp the sidebar's rendered width
    // (a saved/persisted width may exceed the current window, which would push the
    // header's close button past the right edge of the visible area).
    const [windowWidth, setWindowWidth] = useState(() => (typeof window !== 'undefined' ? window.innerWidth : 0));
    useEffect(() => {
        const handleResize = () => setWindowWidth(window.innerWidth);
        window.addEventListener('resize', handleResize);
        return () => window.removeEventListener('resize', handleResize);
    }, []);

    // The floating icon rail sits just left of the artifact panel. The panel's CONTEXT width
    // is only what it asks for — a maxWidth clamp can render it much narrower on small
    // windows, and trusting the context value would strand the rail over the main sidebar.
    // Measure the panel's rendered width instead ([data-right-dock]; this sidebar is closed
    // whenever the rail shows, so the only dock present is the panel).
    const [panelRenderedWidth, setPanelRenderedWidth] = useState(0);
    useLayoutEffect(() => {
        const measure = () => {
            let w = 0;
            document.querySelectorAll('[data-right-dock]').forEach(el => {
                if (el === containerRef.current) return;
                const r = el.getBoundingClientRect();
                if (r.width > 40) w = Math.max(w, r.width);
            });
            setPanelRenderedWidth(w);
        };
        measure();
        // Re-measure after the panel's ~300ms open animation settles; drag-resizes re-fire
        // this effect every frame via artifactPanelOccupiedWidth.
        const settle = setTimeout(measure, 350);
        return () => clearTimeout(settle);
    }, [artifactPanelOccupiedWidth, windowWidth]);

    // The panel may be dragged wide enough to squeeze the chat column to nothing — then the
    // rail's spot ("just left of the panel") lands on the main sidebar / floating chrome.
    // No room → hide the rail instead of letting it pile onto other UI.
    const railLeftEdge = windowWidth - panelRenderedWidth - 12 - 40; // 12px gap + ~40px rail
    const railBlockedLeft = sidebarCollapsed ? 190 : mainSidebarWidth + 10;
    const railSquished = panelRenderedWidth > 0 && railLeftEdge < railBlockedLeft;

    // Handle content visibility with delay for smooth animation
    useEffect(() => {
        if (isOpen) {
            // Delay showing content slightly to let the animation start smoothly
            // This prevents heavy component initialization from blocking the animation
            const timer = setTimeout(() => {
                setIsContentVisible(true);
            }, CONTENT_RENDER_DELAY);
            return () => clearTimeout(timer);
        } else {
            // Delay hiding content until animation completes
            const timer = setTimeout(() => {
                setIsContentVisible(false);
            }, ANIMATION_DURATION);
            return () => clearTimeout(timer);
        }
    }, [isOpen]);

    // Handle resize with requestAnimationFrame for smooth dragging
    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            resizeStartWidthRef.current = width;
            setIsResizing(true);
        },
        [setIsResizing, width]
    );

    useEffect(() => {
        if (!isResizing) return;

        // ONE clamp shared with the render path (dockManualMaxWidth): drag and
        // render previously used different formulas, so a width stored under
        // one layout rendered over the collapsed sidebar's chrome — or buried
        // the chat column entirely — under another. Full coverage is focus
        // mode's job; manual sizing always leaves a chat column standing.
        const availableWidth = dockManualMaxWidth({
            windowWidth: window.innerWidth,
            sidebarCollapsed,
            // Includes the sidebar card's 10px overhang (see sidebarOccupied).
            mainSidebarWidth: sidebarCollapsed || isWin98Theme ? mainSidebarWidth : mainSidebarWidth + 10,
            panelWidth: artifactPanelOccupiedWidth,
        });

        // Track if we started at full width (to allow shrinking past threshold). Use the width
        // captured at drag start (ref) so this effect needn't depend on `width` — the per-frame
        // setWidth below would otherwise re-run it mid-drag and break snap state / churn listeners.
        const startedAtMax = resizeStartWidthRef.current >= availableWidth - 10; // 10px tolerance

        let isSnapping = false;

        const handleMouseMove = (e: MouseEvent) => {
            // Allow resizing to any width, cap at the space left by the left sidebar
            // and the legacy artifact panel. If the viewport is too narrow, allow the
            // rendered width below the usual min so controls remain reachable.
            const minimumWidth = Math.min(ARTIFACT_PANEL_DEFAULTS.minWidth, availableWidth);
            let newWidth = Math.max(minimumWidth, Math.min(availableWidth, window.innerWidth - e.clientX));

            // Auto-maximize when sidebar takes 4/5 of available width, snap to full available width
            // Only snap when expanding, not when shrinking from max width
            const snapThreshold = (4 / 5) * availableWidth;
            const shouldSnap = !startedAtMax && newWidth >= snapThreshold;

            if (shouldSnap) {
                newWidth = availableWidth;
            }

            pendingWidthRef.current = newWidth;

            // Update DOM directly for smooth dragging, skip React state
            if (containerRef.current) {
                // Add smooth transition when snapping, remove when normal dragging
                if (shouldSnap && !isSnapping) {
                    isSnapping = true;
                    containerRef.current.style.transition = 'width 200ms ease-out';
                } else if (!shouldSnap && isSnapping) {
                    isSnapping = false;
                    containerRef.current.style.transition = 'none';
                }
                containerRef.current.style.width = `${newWidth}px`;
            }

            // Sync the React `width` state ~once per frame so elements positioned from the state
            // (the floating outputs/tabs bar) track the divider live during the drag — previously
            // state synced only on mouseup, so that bar jumped to its new spot only on release.
            if (rafRef.current === null) {
                rafRef.current = requestAnimationFrame(() => {
                    rafRef.current = null;
                    if (pendingWidthRef.current !== null) setWidth(pendingWidthRef.current);
                });
            }
        };

        const handleMouseUp = () => {
            // Reset transition style
            if (containerRef.current) {
                containerRef.current.style.transition = '';
            }
            // Sync final width to React state
            if (pendingWidthRef.current !== null) {
                setWidth(pendingWidthRef.current);
                pendingWidthRef.current = null;
            }
            if (rafRef.current) {
                cancelAnimationFrame(rafRef.current);
                rafRef.current = null;
            }
            setIsResizing(false);
        };

        document.addEventListener('mousemove', handleMouseMove);
        document.addEventListener('mouseup', handleMouseUp);

        return () => {
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
            if (rafRef.current) {
                cancelAnimationFrame(rafRef.current);
            }
        };
        // `width` intentionally excluded: the per-frame setWidth would otherwise re-run this effect
        // mid-drag (churning listeners, recomputing snap state). Drag start is captured in a ref.
    }, [isResizing, setIsResizing, setWidth, sidebarCollapsed, mainSidebarWidth, artifactPanelOccupiedWidth, isWin98Theme]);

    // Handle explorer panel resize
    const handleExplorerResizeStart = useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            setIsExplorerResizing(true);
            explorerStartXRef.current = e.clientX;
            explorerStartWidthRef.current = explorerWidth;
        },
        [explorerWidth]
    );

    useEffect(() => {
        if (!isExplorerResizing) return;

        const handleMouseMove = (e: MouseEvent) => {
            const delta = e.clientX - explorerStartXRef.current;
            const newWidth = clampExplorerWidth(explorerStartWidthRef.current + delta);

            // Update DOM directly for smooth dragging
            if (explorerRef.current) {
                explorerRef.current.style.width = `${newWidth}px`;
            }
        };

        const handleMouseUp = (e: MouseEvent) => {
            const delta = e.clientX - explorerStartXRef.current;
            const newWidth = clampExplorerWidth(explorerStartWidthRef.current + delta);
            setExplorerWidth(newWidth);
            setIsExplorerResizing(false);
        };

        document.addEventListener('mousemove', handleMouseMove);
        document.addEventListener('mouseup', handleMouseUp);

        return () => {
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
        };
    }, [isExplorerResizing]);

    // The floating bar is always rendered — its visual presence stays
    // constant across thread entry/switch and across threads with or without
    // a workspace, eliminating the horizontal width shifts that came from
    // gating its render on workspaceId.
    //
    // Opening the sidebar must NEVER depend on the workspace binding being
    // healthy: `isOpen && !!workspaceId` was the recurring "clicking the rail
    // does nothing until a full reload" wedge — every binding race funneled
    // into a dead click. The user's open intent always wins: the shell opens
    // unconditionally, and while the binding is missing (or still pointing at
    // the previous thread's workspace — the stale window below) the content
    // area shows a loading placeholder instead of the wrong file tree, while
    // the self-serve bind effect below converges the binding.
    const isThreadStale = !!urlThreadId && !!threadId && threadId !== urlThreadId;
    const workspaceReady = !!workspaceId && !isThreadStale;
    const effectiveIsOpen = isOpen;

    // Self-serve workspace binding. ChatLayout owns the normal init path (plus a
    // 600ms self-heal), but the sidebar must not depend on those effects having
    // succeeded — any dropped/raced init used to leave the rail dead. Whenever
    // the sidebar is open without a ready binding, resolve the thread's target
    // workspace ourselves and re-init, retrying until the binding converges
    // (initWorkspace's fast paths are idempotent, so repeated calls are free).
    const bindInFlightRef = useRef(false);
    const ensureWorkspaceBound = useCallback(async () => {
        if (!urlThreadId || bindInFlightRef.current) return;
        bindInFlightRef.current = true;
        try {
            const thread = await chatApiClient.getThread(urlThreadId);
            const targetWorkspaceId = thread?.enableArtifacts && thread.artifactWorkspaceId ? thread.artifactWorkspaceId : thread?.workspaceId;
            if (!targetWorkspaceId) return;
            const workspace = await workspaceApiClient.getWorkspace(targetWorkspaceId);
            if (!workspace) return;
            console.warn('[ArtifactSidebar] Open without a ready workspace binding — self-binding', {
                threadId: urlThreadId,
                targetWorkspaceId,
                boundWorkspaceId: workspaceId,
                boundThreadId: threadId,
            });
            await initWorkspace(targetWorkspaceId, workspace.path, thread.enableArtifacts ?? false, thread.metadata?.showHiddenFiles, urlThreadId);
        } catch (error) {
            console.error('[ArtifactSidebar] Self-serve workspace bind failed:', error);
        } finally {
            bindInFlightRef.current = false;
        }
    }, [urlThreadId, workspaceId, threadId, initWorkspace]);
    ensureWorkspaceBoundRef.current = ensureWorkspaceBound;

    useEffect(() => {
        if (!isOpen || workspaceReady || !urlThreadId) return;
        void ensureWorkspaceBound();
        // Keep retrying while open-but-unbound: covers a lost race on the first
        // attempt and threads whose (lazy) workspace only appears after the
        // first message. Stops as soon as workspaceReady flips or the user
        // closes the sidebar.
        const interval = setInterval(() => void ensureWorkspaceBound(), 1500);
        return () => clearInterval(interval);
    }, [isOpen, workspaceReady, urlThreadId, ensureWorkspaceBound]);

    // ---- Browser keep-alive host ----------------------------------------
    // The in-app browser's <webview>s must survive the sidebar CLOSING, not
    // just tab switches: while closed, the agent may still be browsing and the
    // PIP mirror needs live screencast frames. A webview stops painting under
    // display:none (and this whole container unmounts its content 300ms after
    // close anyway), so the browser mounts in a fixed-position host OUTSIDE
    // this width-0/opacity-0 container. Shown → the host is overlaid exactly
    // on a placeholder slot in the content area (rect tracked below); hidden →
    // it moves off-screen at its last real size and keeps painting.
    const browserSlotRef = useRef<HTMLDivElement>(null);
    const [browserRect, setBrowserRect] = useState<{ left: number; top: number; width: number; height: number } | null>(null);
    const browserShown = effectiveIsOpen && workspaceReady && isContentVisible && activeTab === 'preview';
    useLayoutEffect(() => {
        if (!browserShown) return;
        const el = browserSlotRef.current;
        if (!el) return;
        const measure = () => {
            const r = el.getBoundingClientRect();
            if (r.width === 0 && r.height === 0) return; // mid-unmount / hidden; keep the last real rect
            setBrowserRect(prev =>
                prev && prev.left === r.left && prev.top === r.top && prev.width === r.width && prev.height === r.height
                    ? prev
                    : { left: r.left, top: r.top, width: r.width, height: r.height }
            );
        };
        measure();
        const ro = new ResizeObserver(measure);
        ro.observe(el);
        window.addEventListener('resize', measure);
        return () => {
            ro.disconnect();
            window.removeEventListener('resize', measure);
        };
    }, [browserShown]);

    // Fully UNMOUNT the floating rail once its exit animation has had time to
    // finish. Hiding it with animated opacity alone left it in the render tree
    // at z-40, and a wedged/interrupted exit let its icons ghost through the
    // open dock's tab bar (user screenshot: rail Files icon + badge showing
    // under the Browser tab). An unmounted element cannot ghost.
    const [railPinned, setRailPinned] = useState(readRailPinned);
    const [railPeek, setRailPeek] = useState(false);
    const railPeekTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const peekRail = useCallback(() => {
        if (railPeekTimerRef.current) clearTimeout(railPeekTimerRef.current);
        railPeekTimerRef.current = null;
        setRailPeek(true);
    }, []);
    // Linger a beat on leave so the pointer can cross from the edge handle onto the rail
    // (and over the gaps between its buttons) without the rail folding mid-way.
    const unpeekRail = useCallback(() => {
        if (railPeekTimerRef.current) clearTimeout(railPeekTimerRef.current);
        railPeekTimerRef.current = setTimeout(() => setRailPeek(false), RAIL_PEEK_LINGER_MS);
    }, []);
    useEffect(
        () => () => {
            if (railPeekTimerRef.current) clearTimeout(railPeekTimerRef.current);
        },
        []
    );
    const toggleRailPinned = useCallback(() => {
        setRailPinned(prev => {
            writeRailPinned(!prev);
            return !prev;
        });
    }, []);
    const railFolded = !railPinned && !railPeek;
    const railHidden = effectiveIsOpen || railSquished || railFolded;
    const [railUnmounted, setRailUnmounted] = useState(railHidden);
    useEffect(() => {
        if (railHidden) {
            const timer = setTimeout(() => setRailUnmounted(true), 340);
            return () => clearTimeout(timer);
        }
        setRailUnmounted(false);
    }, [railHidden]);

    // Compact (icon-only) tab mode: when the header strip is too narrow for
    // the labelled tabs, CJK labels used to wrap into ugly one-character
    // columns. An invisible full-label copy of the strip is measured against
    // the strip's real width; below it, labels move into tooltips and icons
    // grow a step. 24px of hysteresis keeps the boundary from flickering
    // (compact tabs are narrower, so a naive check oscillates).
    //
    // Compact is not the floor. On Windows/Linux the bar also reserves the
    // window-control cluster (6.5rem), so at the dock's minimum width even
    // icon-only tabs do not fit; the strip used to overflow-scroll, which on
    // Windows means a real scrollbar inside a fixed-height bar — the tabs got
    // pushed up and a scrollbar appeared under them (user report). Now the
    // tabs that do not fit fold into a trailing "…" menu, measured from a
    // second (compact) probe, and the strip never scrolls.
    const tabStripRef = useRef<HTMLDivElement>(null);
    const tabMeasureRef = useRef<HTMLDivElement>(null);
    const compactMeasureRef = useRef<HTMLDivElement>(null);
    const [compactTabs, setCompactTabs] = useState(false);
    const [compactFit, setCompactFit] = useState(Number.POSITIVE_INFINITY);
    useLayoutEffect(() => {
        if (!isContentVisible) return;
        const strip = tabStripRef.current;
        const probe = tabMeasureRef.current;
        const compactProbe = compactMeasureRef.current;
        if (!strip || !probe || !compactProbe) return;
        const update = () => {
            const avail = strip.clientWidth;
            const need = probe.scrollWidth;
            if (avail === 0 || need === 0) return;
            setCompactTabs(prev => (prev ? avail < need + 24 : avail < need));

            // How many compact tabs fit, keeping room for the "…" button
            // whenever at least one has to fold. The probe is absolute, so
            // its size never feeds back into the strip's — no hysteresis
            // needed here.
            const items = Array.from(compactProbe.children) as HTMLElement[];
            const more = items.pop();
            if (!more || items.length === 0) return;
            const gap = parseFloat(getComputedStyle(compactProbe).columnGap) || 0;
            const widths = items.map(el => el.offsetWidth);
            const all = widths.reduce((sum, w) => sum + w, 0) + gap * (widths.length - 1);
            if (all <= avail) {
                setCompactFit(Number.POSITIVE_INFINITY);
                return;
            }
            const budget = avail - more.offsetWidth - gap;
            let used = 0;
            let count = 0;
            for (const w of widths) {
                const next = used + (count > 0 ? gap : 0) + w;
                if (next > budget) break;
                used = next;
                count += 1;
            }
            setCompactFit(count);
        };
        update();
        const observer = new ResizeObserver(update);
        observer.observe(strip);
        observer.observe(probe);
        observer.observe(compactProbe);
        return () => observer.disconnect();
    }, [isContentVisible]);

    // Split the strip into what stays and what folds. The active tab is never
    // folded away: if it lands past the cut, it trades places with the last
    // visible one, so the current view always has its tab on screen.
    const { visibleTabs, foldedTabs } = useMemo(() => {
        if (!compactTabs || compactFit >= tabs.length) return { visibleTabs: tabs, foldedTabs: [] as typeof tabs };
        const visible = tabs.slice(0, compactFit);
        const folded = tabs.slice(compactFit);
        const activeIdx = folded.findIndex(t => t.id === activeTab);
        if (activeIdx >= 0 && visible.length > 0) {
            const swapped = visible[visible.length - 1];
            visible[visible.length - 1] = folded[activeIdx];
            folded[activeIdx] = swapped;
        }
        return { visibleTabs: visible, foldedTabs: folded };
    }, [compactTabs, compactFit, tabs, activeTab]);
    const [tabMenuOpen, setTabMenuOpen] = useState(false);
    const foldedActive = foldedTabs.some(t => t.id === activeTab);

    // Publish the floating bar's actual viewport-bottom into a CSS custom
    // property on :root so other UI (e.g. ConversationTimeline in Chat.tsx)
    // can position itself below the bar without hard-coding magic offsets.
    // Keeps layout responsive: badge changes, theme padding tweaks, future
    // extra tabs all flow through automatically. Re-runs when the rail
    // mounts/unmounts (it fully unmounts while the dock is open); while the
    // rail is unmounted the LAST published value is kept, matching the old
    // always-mounted behaviour.
    useEffect(() => {
        const el = floatingBarRef.current;
        if (!el || typeof window === 'undefined') return;
        const update = () => {
            const rect = el.getBoundingClientRect();
            document.documentElement.style.setProperty('--floating-artifact-bar-bottom', `${rect.bottom}px`);
        };
        update();
        const ro = new ResizeObserver(update);
        ro.observe(el);
        window.addEventListener('resize', update);
        return () => {
            ro.disconnect();
            window.removeEventListener('resize', update);
        };
    }, [railUnmounted]);

    // Drop the CSS var only when the whole sidebar unmounts.
    useEffect(
        () => () => {
            document.documentElement.style.removeProperty('--floating-artifact-bar-bottom');
        },
        []
    );

    // Publish the dock's ACTUAL rendered left edge (viewport px) the same way.
    // The context `width` is the persisted/requested size; the dock clamps
    // what it really renders to the window (resolveDockWidth), so anything
    // laying itself out "just left of the dock" from the context width lands
    // inside the chat column — or over the main sidebar — the moment the
    // stored width exceeds what fits (user report: the conversation timeline
    // sat on the main sidebar's edge with a wide dock open).
    useEffect(() => {
        const el = containerRef.current;
        if (!el || typeof window === 'undefined') return;
        const update = () => {
            document.documentElement.style.setProperty('--artifact-dock-left', `${el.getBoundingClientRect().left}px`);
        };
        update();
        const ro = new ResizeObserver(update);
        ro.observe(el);
        window.addEventListener('resize', update);
        return () => {
            ro.disconnect();
            window.removeEventListener('resize', update);
            document.documentElement.style.removeProperty('--artifact-dock-left');
        };
    }, []);

    // Clamp the rendered width to the available area so the close button at the
    // header's right edge can never be pushed off-screen by a stale/persisted width.
    // The legacy artifact panel is a sibling in the same right-panel flex row, so
    // subtract it too; otherwise the two panels can still overflow together.
    // The sidebar CARD overhangs its width-carrying layer by its m-2.5 left
    // margin (card visual right edge = width + 10) — count that overhang as
    // sidebar-occupied space, or a full-width (focus) dock starts 10px inside
    // the card (user's DevTools finding). win98 renders a square, margin-less
    // sidebar and needs no compensation.
    const sidebarOccupied = sidebarCollapsed ? 0 : mainSidebarWidth + (isWin98Theme ? 0 : 10);
    const availableWidth = Math.max(0, windowWidth - sidebarOccupied - artifactPanelOccupiedWidth);
    const effectiveWidth = resolveDockWidth({
        isFocusMode,
        width,
        availableWidth,
        manualMaxWidth: dockManualMaxWidth({ windowWidth, sidebarCollapsed, mainSidebarWidth: sidebarOccupied, panelWidth: artifactPanelOccupiedWidth }),
    });
    const effectiveMinWidth = Math.min(ARTIFACT_PANEL_DEFAULTS.minWidth, effectiveWidth);
    // Opening the dock in a window too narrow to hold it beside a comfortable
    // chat column grows the window instead of crushing the conversation
    // (Discord request). Main widens only when needed, never past the screen,
    // and an explicit close (ArtifactWorkspaceContext.setIsOpen(false)) hands
    // the width back. Rising edge only: resizing the window afterwards is the
    // person's call, and focus mode takes the whole content area by design.
    const dockOpenWidthRef = useRef(0);
    dockOpenWidthRef.current = windowWidthForDockOpen({
        sidebarOccupied,
        dockWidth: width,
        dockMinWidth: ARTIFACT_PANEL_DEFAULTS.minWidth,
        panelWidth: artifactPanelOccupiedWidth,
    });
    useEffect(() => {
        if (!effectiveIsOpen || isFocusMode || isPhone) return;
        const required = dockOpenWidthRef.current;
        if (window.innerWidth >= required) return;
        void window.windowControls?.ensureWidth?.(required);
        // eslint-disable-next-line react-hooks/exhaustive-deps -- rising edge of open only
    }, [effectiveIsOpen]);
    // Flush against the main sidebar (maximized): Layout drops its content
    // gutter, and the dock drops its own left border — two dividers touching
    // read as a double line.
    // Manual sizing can no longer reach flush (dockManualMaxWidth keeps a
    // chat column) — focus is the only flush state.
    const isFlushMax = isFocusMode;

    return (
        <>
            {/* Floating icon bar - shows when sidebar is closed.
                Pure right-to-left slide-in, tuned for refinement.
                Three carefully synchronized properties form the glide:
                  • x: 88 → 0 — generous travel distance so the long
                    decelerating tail is actually visible. Short distances
                    collapse the curve into a twitch; this lets the
                    deceleration breathe.
                  • ease: [0.22, 1, 0.36, 1] (ease-out-quart) — softer
                    initial velocity than expo-out, then a long graceful
                    settle. Avoids the snappy "shot from a gun" feel; the
                    bar appears to float into place under its own
                    momentum.
                  • duration 0.78s — leisurely enough to read as
                    intentional motion, fast enough to never feel
                    sluggish.
                  • A subtle motion blur (filter: blur 5 → 0) tracks the
                    slide. While moving fast, the bar is softly blurred —
                    mimicking real-world motion blur. As it decelerates,
                    it crisps into focus. This is the Apple-grade detail
                    that turns "smooth slide" into "beautiful arrival".
                  • Opacity completes earlier (0.36s) than the slide so
                    the user sees a fully-formed bar gliding to rest, not
                    a half-faded ghost still materializing.
                Exit (sidebar opens): slides back out with a shorter
                curve and the blur returns — same vocabulary, faster
                tempo — so dismissal stays crisp.
                Plays only on first mount (Main → Chat); Chat-to-Chat
                keeps ChatLayout mounted so no animation re-runs on
                thread switch. */}
            {!railUnmounted && !isPhone && (
                <motion.div
                    ref={floatingBarRef}
                    initial="hidden"
                    animate={railHidden ? 'hidden' : 'visible'}
                    variants={{
                        hidden: {
                            opacity: 0,
                            x: 88,
                            filter: 'blur(5px)',
                            // Hard end-state: opacity alone left the rail in the render
                            // tree, and an interrupted/wedged animation could leave its
                            // icons ghosting through the open dock's tab bar (user
                            // screenshot: rail Files icon + badge under the Browser tab).
                            transitionEnd: { visibility: 'hidden' },
                            transition: {
                                duration: 0.3,
                                ease: [0.4, 0, 1, 1],
                                opacity: { duration: 0.22, ease: [0.4, 0, 1, 1] },
                                filter: { duration: 0.22, ease: [0.4, 0, 1, 1] },
                            },
                        },
                        visible: {
                            visibility: 'visible',
                            opacity: 1,
                            x: 0,
                            filter: 'blur(0px)',
                            // Unpinned, the rail answers a hover: same vocabulary, quicker tempo.
                            transition: railPinned
                                ? {
                                      duration: 0.78,
                                      ease: [0.22, 1, 0.36, 1],
                                      opacity: { duration: 0.36, ease: [0.16, 1, 0.3, 1] },
                                      filter: { duration: 0.52, ease: [0.16, 1, 0.3, 1] },
                                  }
                                : {
                                      duration: 0.3,
                                      ease: [0.22, 1, 0.36, 1],
                                      opacity: { duration: 0.16, ease: [0.16, 1, 0.3, 1] },
                                      filter: { duration: 0.22, ease: [0.16, 1, 0.3, 1] },
                                  },
                        },
                    }}
                    className={cn(
                        // artifact-rail: win98 theme hook (raised silver toolbar there)
                        'artifact-rail fixed top-14 z-40',
                        'flex flex-col items-center px-1 py-1.5 gap-0.5',
                        'bg-background/95 backdrop-blur-sm',
                        'border border-border/60 rounded-xl shadow-lg'
                    )}
                    style={{
                        // Sit just left of the legacy artifact panel (mermaid/code/svg preview) when it
                        // is docked on the right, so this floating rail never overlaps the panel's own
                        // controls. `artifactPanelOccupiedWidth` is 0 when no panel is open, falling back
                        // to the usual 12px (right-3) gap; it tracks the panel live on open/close/resize.
                        right: panelRenderedWidth + 12,
                        pointerEvents: railHidden ? 'none' : 'auto',
                        willChange: 'transform, opacity, filter',
                    }}
                    onMouseEnter={railPinned ? undefined : peekRail}
                    onMouseLeave={railPinned ? undefined : unpeekRail}
                >
                    {tabs.map(tab => {
                        const Icon = tab.icon;
                        const isPreviewRunning = tab.id === 'preview' && previewServer?.status === 'running';
                        const hasUncommittedChanges = tab.id === 'commit' && uncommittedCount > 0;
                        const hasFileWrites = tab.id === 'diff' && fileWritesCount > 0;
                        return (
                            <Tooltip key={tab.id}>
                                <TooltipTrigger asChild>
                                    <button
                                        className={cn(
                                            'relative p-1.5 rounded-md text-muted-foreground transition-all duration-200',
                                            'hover:text-foreground hover:bg-muted/70',
                                            'active:scale-95'
                                        )}
                                        onClick={() => {
                                            setActiveTab(tab.id);
                                            setIsOpen(true);
                                        }}
                                    >
                                        <Icon className="size-4" />
                                        {isPreviewRunning && (
                                            <span className="absolute top-1 right-1 size-2 rounded-full bg-emerald-500 shadow-[0_0_6px_rgba(16,185,129,0.6)]" />
                                        )}
                                        {hasUncommittedChanges && (
                                            <span className="absolute -top-0.5 -right-0.5 min-w-[14px] h-[14px] px-1 flex items-center justify-center rounded-full bg-primary text-primary-foreground text-[9px] font-medium">
                                                {uncommittedCount > 99 ? '99+' : uncommittedCount}
                                            </span>
                                        )}
                                        {hasFileWrites && (
                                            <span className="absolute -top-0.5 -right-0.5 min-w-[14px] h-[14px] px-1 flex items-center justify-center rounded-full bg-muted-foreground/80 text-background text-[9px] font-medium">
                                                {fileWritesCount > 99 ? '99+' : fileWritesCount}
                                            </span>
                                        )}
                                    </button>
                                </TooltipTrigger>
                                <TooltipContent side="left">{i18n.t(tab.labelKey)}</TooltipContent>
                            </Tooltip>
                        );
                    })}
                    <div className="my-0.5 h-px w-4 bg-border/70" aria-hidden />
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <button
                                data-testid="artifact-rail-pin"
                                aria-pressed={railPinned}
                                className={cn(
                                    'relative p-1.5 rounded-md transition-all duration-200 active:scale-95',
                                    railPinned
                                        ? 'text-muted-foreground/60 hover:text-foreground hover:bg-muted/70'
                                        : 'text-muted-foreground hover:text-foreground hover:bg-muted/70'
                                )}
                                onClick={toggleRailPinned}
                            >
                                {railPinned ? <PinOff className="size-3.5" /> : <Pin className="size-3.5" />}
                            </button>
                        </TooltipTrigger>
                        <TooltipContent side="left">{i18n.t(railPinned ? 'artifactsUi.railUnpin' : 'artifactsUi.railPin')}</TooltipContent>
                    </Tooltip>
                </motion.div>
            )}

            {/* Unpinned: the rail's only trace is this handle at the edge — hover (or click)
                slides the rail in; it folds back once the pointer leaves. The hit area is
                wider than the visible sliver so it is easy to reach with a flick to the edge. */}
            {!railPinned && !effectiveIsOpen && !railSquished && !isPhone && (
                <div
                    data-testid="artifact-rail-handle"
                    role="button"
                    aria-label={i18n.t('artifactsUi.railShow')}
                    className="fixed top-14 z-40 flex h-12 w-3 cursor-pointer items-center justify-end"
                    style={{ right: panelRenderedWidth }}
                    onMouseEnter={peekRail}
                    onMouseLeave={unpeekRail}
                    onClick={peekRail}
                >
                    <div
                        className={cn(
                            'h-7 w-[3px] rounded-l-full bg-muted-foreground/35 transition-opacity duration-200',
                            railFolded ? 'opacity-100' : 'opacity-0'
                        )}
                    />
                </div>
            )}

            {/* Main sidebar */}
            <div
                ref={containerRef}
                data-right-dock={effectiveIsOpen ? '' : undefined}
                data-dock-flush={effectiveIsOpen && isFlushMax ? '' : undefined}
                className={cn(
                    'flex-shrink-0 bg-muted/30 relative overflow-hidden',
                    !isFlushMax && 'border-l border-border',
                    !isResizing && 'transition-[width,opacity] ease-out',
                    isResizing && 'select-none'
                )}
                style={{
                    width: effectiveIsOpen ? effectiveWidth : 0,
                    minWidth: effectiveIsOpen ? effectiveMinWidth : 0,
                    opacity: effectiveIsOpen ? 1 : 0,
                    // Focus mode: apply the computed width instantly. A width
                    // transition around a native <webview> resize can wedge
                    // mid-flight (see Layout's dockFlush note) and a flush dock
                    // parked short of full width is exactly the reported
                    // "collapse the sidebar → dead strip on the left" state.
                    transitionDuration: isResizing || isFlushMax ? '0ms' : `${ANIMATION_DURATION}ms`,
                }}
            >
                {/* Resize handle */}
                <div
                    ref={resizeRef}
                    className={cn(
                        'absolute left-0 top-0 bottom-0 w-1 cursor-col-resize z-10',
                        'hover:bg-primary/20',
                        isResizing && 'bg-primary/30',
                        // Focus mode sizes the dock itself (full row) — a manual drag
                        // here bypassed that and wrote a partial width straight into
                        // the DOM while the floating composer kept its full-area
                        // position (user report: composer neither moves nor resizes
                        // with the divider). No resizing while focused.
                        (!effectiveIsOpen || isFocusMode) && 'pointer-events-none'
                    )}
                    title={i18n.t('layout.dividerHint')}
                    onMouseDown={handleMouseDown}
                    onDoubleClick={resetWidth}
                >
                    <div className="absolute left-0 top-1/2 -translate-y-1/2 -translate-x-1/2 p-0.5 rounded bg-muted opacity-0 hover:opacity-100 transition-opacity">
                        <GripVertical className="size-3 text-muted-foreground" />
                    </div>
                </div>

                {/* Content wrapper - maintains width during animation */}
                {isContentVisible && (
                    <div className="h-full flex flex-col overflow-hidden">
                        {/* win98-only navy band topping the dock (hidden elsewhere); a real
                            element rather than ::before so it can be a window-drag region. */}
                        <div className="win98-dock-band hidden flex-shrink-0" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties} />
                        {/* Header with tabs - add left padding when sidebar is wide to avoid traffic lights and toolbar buttons */}
                        {/* WebkitAppRegion: drag allows dragging the window from this area */}
                        {/* h-12 puts the border-b at 48px, level with the chat TitleBar divider; the
                            tabs are centered in that band so the gaps to the window's top edge above
                            and to the divider below are equal */}
                        <div
                            className="dock-tab-bar flex items-center justify-between border-b border-border px-3 h-12 flex-shrink-0"
                            style={
                                {
                                    // Add left padding when sidebar extends into toolbar area (only when left sidebar is collapsed)
                                    // When left sidebar is expanded, toolbar buttons move right with it
                                    // Toolbar area: traffic lights (~74px) + 3 buttons (~90px) = ~164px, add some margin = 175px
                                    paddingLeft: sidebarCollapsed ? Math.max(12, 175 - (windowWidth - effectiveWidth)) : 12,
                                    // Windows/Linux: the window's min/max/close cluster is a
                                    // fixed overlay at the window's top-right (Layout), and the
                                    // dock always touches that corner — keep the tab strip and
                                    // the × clear of it.
                                    paddingRight: windowChromeRightPadding(platform, isWin98Theme, windowControlsHidden),
                                    WebkitAppRegion: 'drag',
                                } as React.CSSProperties
                            }
                        >
                            {/* py-2 keeps the focus ring/outline on the active tab from being clipped:
                                overflow-x-auto forces overflow-y to compute to `auto`, so without vertical
                                padding the scrollport (== button height) cuts off the 2px outline + 2px
                                offset at the top and bottom of the focused tab. Spacing here rem-scales
                                with the UI font size, so py-2 keeps a margin above the fixed 4px outline
                                reach even at smaller font sizes. */}
                            {/* Outer flex-1 carries NO app-region override, so the empty
                                run between the last tab and the × inherits the bar's
                                drag region — the whole strip used to be no-drag and the
                                header's blank space couldn't move the window (user
                                report). Only the inner, content-sized tab row opts out. */}
                            <div ref={tabStripRef} className="relative flex min-w-0 flex-1 items-center">
                                {/* Invisible full-label copy of the strip: its natural width is
                                    what the labelled tabs WOULD need, measured without the
                                    feedback loop of measuring the real (possibly compact) strip.
                                    Drives the compact (icon-only) mode below. */}
                                <div ref={tabMeasureRef} aria-hidden className="invisible absolute left-0 top-0 flex items-center gap-0.5 whitespace-nowrap">
                                    {tabs.map(tab => (
                                        <span key={tab.id} className={TAB_BUTTON_CLASS + ' px-2.5'}>
                                            {renderTabBody(tab, false)}
                                        </span>
                                    ))}
                                </div>
                                {/* Compact copy of the strip, "…" button included: per-tab
                                    widths (badges and all) for the fold count above. */}
                                <div
                                    ref={compactMeasureRef}
                                    aria-hidden
                                    className="invisible absolute left-0 top-0 flex items-center gap-0.5 whitespace-nowrap"
                                >
                                    {tabs.map(tab => (
                                        <span key={tab.id} className={TAB_BUTTON_CLASS + ' px-2'}>
                                            {renderTabBody(tab, true)}
                                        </span>
                                    ))}
                                    <span className={TAB_BUTTON_CLASS + ' px-2'}>
                                        <Ellipsis className="size-4" />
                                    </span>
                                </div>
                                {/* py-2 keeps the focus outline unclipped inside the clipped
                                    row (see the comment above the bar). overflow-hidden, never
                                    auto: what does not fit folds into the "…" menu, and a
                                    scrollbar inside a fixed-height bar is exactly the shift
                                    this replaces. */}
                                <div
                                    className="flex max-w-full items-center gap-0.5 overflow-hidden py-2"
                                    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                                >
                                    {visibleTabs.map(tab => {
                                        const isActive = activeTab === tab.id;
                                        const tabButton = (
                                            <button
                                                key={compactTabs ? undefined : tab.id}
                                                data-state={isActive ? 'active' : 'inactive'}
                                                className={cn(
                                                    TAB_BUTTON_CLASS,
                                                    compactTabs ? 'px-2' : 'px-2.5',
                                                    isActive ? 'text-foreground bg-muted' : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
                                                )}
                                                onClick={() => setActiveTab(tab.id)}
                                            >
                                                {renderTabBody(tab, compactTabs)}
                                            </button>
                                        );
                                        if (!compactTabs) return tabButton;
                                        return (
                                            <Tooltip key={tab.id}>
                                                <TooltipTrigger asChild>{tabButton}</TooltipTrigger>
                                                <TooltipContent side="bottom">{i18n.t(tab.labelKey)}</TooltipContent>
                                            </Tooltip>
                                        );
                                    })}
                                    {foldedTabs.length > 0 && (
                                        <Popover open={tabMenuOpen} onOpenChange={setTabMenuOpen}>
                                            <PopoverTrigger asChild>
                                                <button
                                                    data-state={foldedActive ? 'active' : 'inactive'}
                                                    aria-label={i18n.t('artifactsUi.moreTabs')}
                                                    className={cn(
                                                        TAB_BUTTON_CLASS,
                                                        'px-2',
                                                        foldedActive
                                                            ? 'text-foreground bg-muted'
                                                            : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
                                                    )}
                                                >
                                                    <Ellipsis className="size-4" />
                                                </button>
                                            </PopoverTrigger>
                                            <PopoverContent align="end" sideOffset={6} className="w-auto min-w-36 p-1">
                                                {foldedTabs.map(tab => {
                                                    const isActive = activeTab === tab.id;
                                                    return (
                                                        <button
                                                            key={tab.id}
                                                            data-state={isActive ? 'active' : 'inactive'}
                                                            className={cn(
                                                                'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs font-medium whitespace-nowrap transition-colors',
                                                                isActive
                                                                    ? 'text-foreground bg-muted'
                                                                    : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
                                                            )}
                                                            onClick={() => {
                                                                setActiveTab(tab.id);
                                                                setTabMenuOpen(false);
                                                            }}
                                                        >
                                                            {renderTabBody(tab, false)}
                                                        </button>
                                                    );
                                                })}
                                            </PopoverContent>
                                        </Popover>
                                    )}
                                </div>
                            </div>
                            {/* Landing slot for the thread Outputs button: while the dock is
                                open it docks HERE as a real flex sibling (see
                                ThreadResourcesButton) — a flex child cannot overlap the tabs
                                or the ×, which its floating/dodging incarnation kept doing. */}
                            <div
                                data-dock-header-slot
                                className="flex flex-shrink-0 items-center"
                                style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                            />
                            {/* Pinned to this thread: leaving and coming back finds the dock
                                open. Unpinned (the default), every thread switch closes it. */}
                            {urlThreadId && (
                                <Tooltip>
                                    <TooltipTrigger asChild>
                                        <button
                                            data-testid="artifact-dock-pin"
                                            aria-pressed={dockPinned}
                                            className={cn(
                                                'flex-shrink-0 p-1.5 rounded-md transition-colors',
                                                dockPinned
                                                    ? 'text-foreground bg-muted/50 hover:bg-muted'
                                                    : 'text-muted-foreground hover:text-foreground hover:bg-muted/50'
                                            )}
                                            style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                                            onClick={() => setSidebarPinned(urlThreadId, !dockPinned)}
                                        >
                                            {dockPinned ? <PinOff className="size-4" /> : <Pin className="size-4" />}
                                        </button>
                                    </TooltipTrigger>
                                    <TooltipContent side="bottom">{i18n.t(dockPinned ? 'artifactsUi.dockUnpin' : 'artifactsUi.dockPin')}</TooltipContent>
                                </Tooltip>
                            )}
                            <button
                                className="flex-shrink-0 p-1.5 rounded-md text-muted-foreground hover:text-foreground hover:bg-muted/50 transition-colors"
                                style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                                onClick={() => setIsOpen(false)}
                            >
                                <X className="size-4" />
                            </button>
                        </div>

                        {/* Content area. Until the workspace binding is ready, show a
                            loading placeholder instead of tab content — the bound context
                            may still belong to the previous thread (stale window) or be
                            empty, and rendering it would show the wrong file tree. The
                            self-serve bind effect above is converging this state. */}
                        {!workspaceReady ? (
                            <div className="flex-1 flex flex-col items-center justify-center gap-3 text-muted-foreground">
                                <Loader2 className="size-5 animate-spin" />
                                <div className="text-xs">{i18n.t('artifactsUi.preparingWorkspace')}</div>
                            </div>
                        ) : (
                            <div className="flex-1 flex flex-col overflow-hidden min-h-0 min-w-0">
                                {activeTab === 'files' && (
                                    <div className={cn('h-full w-full flex', isExplorerResizing && 'select-none')}>
                                        {/* File explorer panel — fully hidden when collapsed (no leftover rail);
                                        the expand control lives in the preview toolbar instead. */}
                                        {!explorerCollapsed && (
                                            <div
                                                ref={explorerRef}
                                                className="flex-shrink-0 border-r border-border overflow-auto relative"
                                                style={{ width: explorerWidth }}
                                            >
                                                <FileExplorer onCollapse={() => setExplorerCollapsed(true)} />
                                                {/* Resize handle */}
                                                <div
                                                    className={cn(
                                                        'absolute right-0 top-0 bottom-0 w-1 cursor-col-resize z-10',
                                                        'hover:bg-primary/20',
                                                        isExplorerResizing && 'bg-primary/30'
                                                    )}
                                                    title={i18n.t('layout.dividerHint')}
                                                    onMouseDown={handleExplorerResizeStart}
                                                    onDoubleClick={() => setExplorerWidth(EXPLORER_DEFAULT_WIDTH)}
                                                />
                                            </div>
                                        )}
                                        {/* File preview panel */}
                                        <div className="flex-1 overflow-hidden min-w-0 h-full">
                                            {selectedFilePath ? (
                                                <FilePreview explorerCollapsed={explorerCollapsed} onExpandExplorer={() => setExplorerCollapsed(false)} />
                                            ) : (
                                                <div className="flex h-full w-full flex-col">
                                                    {explorerCollapsed && (
                                                        <div className="flex h-8 shrink-0 items-center border-b border-border px-2">
                                                            <Tooltip>
                                                                <TooltipTrigger asChild>
                                                                    <button
                                                                        className="flex size-6 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                                                        onClick={() => setExplorerCollapsed(false)}
                                                                    >
                                                                        <PanelLeftOpen className="size-4" />
                                                                    </button>
                                                                </TooltipTrigger>
                                                                <TooltipContent side="right">{i18n.t('artifactsUi.showExplorer')}</TooltipContent>
                                                            </Tooltip>
                                                        </div>
                                                    )}
                                                    <div className="flex flex-1 items-center justify-center text-sm text-muted-foreground">
                                                        {i18n.t('artifactsUi.selectFileToPreview')}
                                                    </div>
                                                </div>
                                            )}
                                        </div>
                                    </div>
                                )}

                                {activeTab === 'diff' && <WorkspaceDiffViewer />}

                                {activeTab === 'commit' && <GitPanel />}

                                {/* Terminal is always mounted to preserve state across tab switches.
                                The pty runs on the alma backend; on iOS that's the user's remote Mac,
                                so the terminal works as a remote shell via /ws/terminal/:id. */}
                                <div className={cn('flex-1 min-h-0', activeTab !== 'terminal' && 'hidden')}>
                                    <TerminalContainer isVisible={activeTab === 'terminal'} />
                                </div>

                                {/* Browser slot. The real browser lives in the fixed keep-alive host
                                below (outside this container) so its webviews survive tab switches
                                AND the sidebar closing; this placeholder only reserves the layout
                                box the host overlays. */}
                                <div ref={browserSlotRef} className={cn('flex-1 min-h-0', activeTab !== 'preview' && 'hidden')} />

                                {activeTab === 'tools' && <ToolRunsPanel />}
                                {activeTab === 'mentions' && <MentionInspector threadId={threadId} />}
                            </div>
                        )}
                    </div>
                )}
            </div>

            {/* Browser keep-alive host (see the comment at browserSlotRef). Mounted
                whenever the Browser tab is shown OR the workspace has live browser
                tabs — so closing the sidebar mid-browse keeps the webviews alive
                (off-screen at real size, still painting → still feeding the PIP),
                while workspaces that never opened a tab pay nothing. Sits after the
                sidebar in the DOM so it paints above the empty slot; the sidebar's
                z-10 resize handle still wins at the left edge. */}
            {(browserShown || hasBrowserTabs) && (
                <div
                    aria-hidden={browserShown ? undefined : true}
                    style={
                        browserShown && browserRect
                            ? { position: 'fixed', left: browserRect.left, top: browserRect.top, width: browserRect.width, height: browserRect.height }
                            : {
                                  position: 'fixed',
                                  // Hidden ≠ off-screen: Chromium stops compositing webview guests
                                  // whose element leaves the viewport (no BeginFrames → the PIP
                                  // screencast starves), so park the host INSIDE the viewport at
                                  // its real size and hide it with opacity:0. The embedder skips
                                  // drawing the layer but the guest surface keeps producing frames
                                  // (guest visibility tracks viewport intersection, not opacity) —
                                  // verified live via /api/iab/pip/frame. z:-1 alone can't hide it:
                                  // ancestor stacking contexts put this above the app UI.
                                  left: 60,
                                  top: 60,
                                  width: browserRect?.width ?? 1024,
                                  height: browserRect?.height ?? 768,
                                  zIndex: -1,
                                  opacity: 0,
                                  pointerEvents: 'none',
                              }
                    }
                >
                    <PreviewContainer isVisible={browserShown} />
                </div>
            )}
            <BackgroundAgentBrowsers currentWorkspaceId={workspaceId} width={browserRect?.width ?? 1024} height={browserRect?.height ?? 768} />
        </>
    );
});
