import React, { useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useParams } from 'react-router-dom';
import { Provider as JotaiProvider } from 'jotai';
import { useTranslation } from 'react-i18next';
import { X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import {
    axisOfSide,
    isSplitBranch,
    leavesOf,
    maxPanesFor,
    normalizeRatios,
    resizeSplitRatios,
    visiblePaneRange,
    type ChatSplitBranch,
    type ChatSplitNode,
    type ChatSplitSide,
} from '@/lib/chatSplit';
import { containerOf, getChatSplitTreeStore, insertPane, removePane, setBranchRatios, treeOf, type ChatSplitPath } from '@/lib/chatSplitTrees';
import { useChatSplitTrees } from '@/hooks/useChatSplitTrees';
import { ThreadPaneContext, type ThreadPaneContextValue } from '@/contexts/threadPaneContextDef';
import { ArtifactPanelContext } from '@/contexts/artifactPanelContextDef';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import type { BroadcastMessage } from '@/services';
import { useThreads } from '@/hooks/useThreads';

/** No pane may shrink under this (px) along the split axis. */
const MIN_PANE_PX = 280;

interface ChatSplitHostProps {
    /** The routed pane's tree: the route's <Chat /> under the outer ChatLayout. */
    children: ReactNode;
    /** A split pane's tree: a ChatLayout around the route's <Chat />. Keep its identity stable; it is mounted once per split pane. */
    secondary: ReactNode;
}

/** A branch's place in the tree as a map key. */
function pathKeyOf(path: ChatSplitPath): string {
    return path.join('.');
}

function pathFromKey(key: string): number[] {
    return key === '' ? [] : key.split('.').map(Number);
}

/** A stable identity for a child slot: the pane's id, or the first pane of a nested branch. */
function childKey(node: ChatSplitNode): string {
    return isSplitBranch(node) ? `${leavesOf(node)[0]}/` : node;
}

/**
 * The routed conversation plus the panes split off it. Each split pane is a
 * full conversation — its own history and composer — the way a split editor
 * holds several files, nested in rows and columns the way they were dropped.
 *
 * A split pane runs the same ChatLayout + Chat code as the routed one and
 * reads its thread from ThreadPaneContext instead of the URL. It gets its own
 * jotai store so per-pane UI atoms (composer draft, scroll, selection) stay
 * apart, and detached artifact contexts so it never rebinds the window-wide
 * rail. The one thing all panes share is the server-fed thread cache.
 */
export const ChatSplitHost = React.memo(function ChatSplitHost({ children, secondary: secondaryTree }: ChatSplitHostProps) {
    const { threadId: routeThreadId } = useParams<{ threadId: string }>();
    const trees = useChatSplitTrees();
    const { threads, isLoading: threadsLoading } = useThreads(true);

    // The window shows the routed thread's remembered tree: opening any
    // member brings the whole layout back, and a thread in no tree shows
    // alone. That is also how navigating onto a split pane's own thread
    // resolves — the panes stay put and the routed role moves.
    const tree = routeThreadId ? treeOf(trees, routeThreadId) : null;

    const dropThread = useCallback((anchorThreadId: string, threadId: string, side: ChatSplitSide) => {
        const store = getChatSplitTreeStore();
        store.set(insertPane(store.get(), anchorThreadId, threadId, side));
    }, []);
    const closePane = useCallback((threadId: string) => {
        const store = getChatSplitTreeStore();
        store.set(removePane(store.get(), threadId));
    }, []);
    const rememberRatios = useCallback(
        (path: ChatSplitPath, ratios: number[]) => {
            if (!routeThreadId) return;
            const store = getChatSplitTreeStore();
            store.set(setBranchRatios(store.get(), routeThreadId, path, ratios));
        },
        [routeThreadId]
    );

    // A deleted thread leaves nothing to show — and nothing to remember.
    useEffect(() => {
        return chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type !== 'thread_deleted') return;
            const data = message.data as { id?: string };
            if (!data?.id) return;
            closePane(data.id);
        });
    }, [closePane]);
    // A member deleted while this window was elsewhere: drop it once the
    // full thread list is in and does not know it.
    useEffect(() => {
        if (!tree || threadsLoading || threads.length === 0) return;
        const known = new Set(threads.map(thread => thread.id));
        for (const pane of leavesOf(tree)) {
            if (!known.has(pane)) closePane(pane);
        }
    }, [tree, threads, threadsLoading, closePane]);

    // Each branch's element, by path, so a drop can be measured against the
    // container it would land in at the moment it hovers.
    const branchElements = useRef(new Map<string, HTMLElement>());
    const registerBranch = useCallback((key: string, element: HTMLElement | null) => {
        if (element) branchElements.current.set(key, element);
        else branchElements.current.delete(key);
    }, []);
    // Room for `threadId` on `side` of `anchorId`: one more pane along its
    // container when they line up that way, else two panes' worth across it
    // for the pair the anchor's slot would become. A pane the anchor's
    // container already holds only moves, so it does not count.
    const canSplit = useCallback(
        (anchorId: string, side: ChatSplitSide, threadId: string) => {
            if (!anchorId || threadId === anchorId) return false;
            if (!tree) return true;
            const at = containerOf(tree, anchorId);
            if (!at) return true;
            const axis = axisOfSide(side);
            const rect = branchElements.current.get(pathKeyOf(at.path))?.getBoundingClientRect();
            const along = rect ? (axis === 'row' ? rect.width : rect.height) : 0;
            if (at.branch.axis !== axis) return along >= 2 * MIN_PANE_PX;
            const siblings = at.branch.children.length - (at.branch.children.includes(threadId) ? 1 : 0);
            return siblings < maxPanesFor(along, MIN_PANE_PX);
        },
        [tree]
    );

    const primaryPane = useMemo<ThreadPaneContextValue>(
        () => ({
            threadId: undefined,
            secondary: false,
            tree,
            canSplit: (side, threadId) => canSplit(routeThreadId ?? '', side, threadId),
            dropThread,
            closePane,
        }),
        [tree, canSplit, routeThreadId, dropThread, closePane]
    );

    const renderLeaf = useCallback(
        (threadId: string, underRail: boolean) => {
            if (threadId === routeThreadId) {
                return <ThreadPaneContext.Provider value={primaryPane}>{children}</ThreadPaneContext.Provider>;
            }
            return (
                <SplitPane threadId={threadId} tree={tree} canSplit={canSplit} dropThread={dropThread} closePane={closePane} underRail={underRail}>
                    {secondaryTree}
                </SplitPane>
            );
        },
        [routeThreadId, primaryPane, children, tree, canSplit, dropThread, closePane, secondaryTree]
    );

    if (!tree || !routeThreadId) {
        return <ThreadPaneContext.Provider value={primaryPane}>{children}</ThreadPaneContext.Provider>;
    }

    return (
        <SplitBranchFrame
            branch={tree}
            pathKey=""
            routedId={routeThreadId}
            atTopRight
            onRatiosSettled={rememberRatios}
            registerBranch={registerBranch}
            renderLeaf={renderLeaf}
        />
    );
});

/** One split pane: its own context, store and artifact detachment around the shared tree. */
function SplitPane({
    threadId,
    tree,
    canSplit,
    dropThread,
    closePane,
    underRail,
    children,
}: {
    threadId: string;
    tree: ChatSplitBranch | null;
    canSplit: (anchorId: string, side: ChatSplitSide, threadId: string) => boolean;
    dropThread: ThreadPaneContextValue['dropThread'];
    closePane: ThreadPaneContextValue['closePane'];
    underRail: boolean;
    children: ReactNode;
}) {
    const pane = useMemo<ThreadPaneContextValue>(
        () => ({ threadId, secondary: true, tree, canSplit: (side, dropped) => canSplit(threadId, side, dropped), dropThread, closePane }),
        [threadId, tree, canSplit, dropThread, closePane]
    );
    return (
        <ThreadPaneContext.Provider value={pane}>
            <JotaiProvider>
                <DetachedArtifactContexts>
                    <SecondaryPaneFrame threadId={threadId} underRail={underRail} onClose={() => closePane(threadId)}>
                        {children}
                    </SecondaryPaneFrame>
                </DetachedArtifactContexts>
            </JotaiProvider>
        </ThreadPaneContext.Provider>
    );
}

const neverSplit = () => false;

/**
 * One conversation on its own beside a surface that is not a chat — the Team
 * page's private side pane. It runs the same split-pane conversation (own
 * store, detached artifact contexts) but is in no split tree: nothing splits
 * further off it, and closing it calls `onClose`. `actions` sits in the
 * title row before the close control.
 */
export function StandaloneThreadPane({
    threadId,
    onClose,
    actions,
    headerClassName,
    children,
}: {
    threadId: string;
    onClose: () => void;
    actions?: ReactNode;
    /** Lets the host line the pane's header up with its own. */
    headerClassName?: string;
    /** A ChatLayout around <Chat />, stable across renders. */
    children: ReactNode;
}) {
    const pane = useMemo<ThreadPaneContextValue>(
        () => ({ threadId, secondary: true, tree: null, canSplit: neverSplit, dropThread: noop, closePane: onClose }),
        [threadId, onClose]
    );
    return (
        <ThreadPaneContext.Provider value={pane}>
            <JotaiProvider>
                <DetachedArtifactContexts>
                    <SecondaryPaneFrame threadId={threadId} underRail={false} onClose={onClose} actions={actions} headerClassName={headerClassName}>
                        {children}
                    </SecondaryPaneFrame>
                </DetachedArtifactContexts>
            </JotaiProvider>
        </ThreadPaneContext.Provider>
    );
}

/**
 * One branch of the tree: its children in order with a divider between each
 * pair, a pane rendered through `renderLeaf` and a nested branch as another
 * frame. When the branch has more children than fit along its axis (a rail
 * opened, say), only as many as fit show, the routed one always among them;
 * the tree keeps its members and the rest return with the room.
 */
function SplitBranchFrame({
    branch,
    pathKey,
    routedId,
    atTopRight,
    onRatiosSettled,
    registerBranch,
    renderLeaf,
}: {
    branch: ChatSplitBranch;
    /** The branch's path from the root, as a key. */
    pathKey: string;
    routedId: string;
    /** Whether this branch reaches the window's top-right corner, where the artifact rail floats. */
    atTopRight: boolean;
    onRatiosSettled: (path: ChatSplitPath, ratios: number[]) => void;
    registerBranch: (key: string, element: HTMLElement | null) => void;
    renderLeaf: (threadId: string, underRail: boolean) => ReactNode;
}) {
    const horizontal = branch.axis === 'row';
    const count = branch.children.length;
    const containerRef = useRef<HTMLDivElement | null>(null);
    const containerCallback = useCallback(
        (element: HTMLDivElement | null) => {
            containerRef.current = element;
            registerBranch(pathKey, element);
        },
        [pathKey, registerBranch]
    );
    // How many children fit along the axis, measured; two until it has measured.
    const [capacity, setCapacity] = useState(2);
    const routedAt = branch.children.findIndex(child => leavesOf(child).includes(routedId));
    const [start, end] = visiblePaneRange(count, routedAt, capacity);
    const visible = branch.children.slice(start, end);
    const fullRatios = useMemo(() => normalizeRatios(branch.ratios, count), [branch.ratios, count]);
    const visibleRatios = useMemo(() => normalizeRatios(fullRatios.slice(start, end), end - start), [fullRatios, start, end]);

    // Each child's share of the axis, local while a divider moves; a
    // different child list starts over from the branch's shares without
    // remounting the children that stay.
    const paneKey = visible.map(childKey).join('|');
    const [shares, setShares] = useState(() => ({ key: paneKey, ratios: visibleRatios }));
    // The latest shares, readable from the pointer handlers without waiting for a render.
    const ratiosRef = useRef(shares.ratios);
    if (shares.key !== paneKey) {
        const next = { key: paneKey, ratios: visibleRatios };
        ratiosRef.current = next.ratios;
        setShares(next);
    }
    const ratios = shares.key === paneKey ? shares.ratios : ratiosRef.current;
    const paneKeyRef = useRef(paneKey);
    paneKeyRef.current = paneKey;
    const setRatios = (next: number[]) => setShares({ key: paneKeyRef.current, ratios: next });
    const [resizing, setResizing] = useState(false);

    // Room along the axis decides how many children the branch shows.
    useLayoutEffect(() => {
        const container = containerRef.current;
        if (!container) return;
        const measure = () => {
            const rect = container.getBoundingClientRect();
            setCapacity(maxPanesFor(horizontal ? rect.width : rect.height, MIN_PANE_PX));
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(container);
        return () => observer.disconnect();
    }, [horizontal]);

    // The visible children keep their combined share of the branch; only how they divide it changes.
    const settle = useCallback(
        (settled: number[]) => {
            if (settled.length !== end - start) return;
            const share = fullRatios.slice(start, end).reduce((acc, r) => acc + r, 0);
            const merged = fullRatios.map((r, i) => (i >= start && i < end ? settled[i - start] * share : r));
            onRatiosSettled(pathFromKey(pathKey), merged);
        },
        [fullRatios, start, end, onRatiosSettled, pathKey]
    );

    const onDividerPointerDown = useCallback(
        (index: number, e: React.PointerEvent<HTMLDivElement>) => {
            if (e.button !== 0) return;
            const container = containerRef.current;
            if (!container) return;
            e.preventDefault();
            e.currentTarget.setPointerCapture(e.pointerId);
            setResizing(true);
            const rect = container.getBoundingClientRect();
            const total = horizontal ? rect.width : rect.height;
            const startAlong = horizontal ? e.clientX : e.clientY;
            const startRatios = ratiosRef.current;
            const move = (ev: PointerEvent) => {
                const along = horizontal ? ev.clientX : ev.clientY;
                const next = resizeSplitRatios(startRatios, index, (along - startAlong) / total, total, MIN_PANE_PX);
                ratiosRef.current = next;
                setRatios(next);
            };
            const up = () => {
                setResizing(false);
                settle(ratiosRef.current);
                window.removeEventListener('pointermove', move);
                window.removeEventListener('pointerup', up);
                window.removeEventListener('pointercancel', up);
            };
            window.addEventListener('pointermove', move);
            window.addEventListener('pointerup', up);
            window.addEventListener('pointercancel', up);
        },
        [horizontal, settle]
    );

    const last = visible.length - 1;
    return (
        <div
            ref={containerCallback}
            data-chat-split-branch={branch.axis}
            className={cn('flex h-full w-full min-h-0 min-w-0', horizontal ? 'flex-row' : 'flex-col', resizing && 'select-none')}
        >
            {visible.map((child, index) => {
                // The top-right slot of a row is its last child; of a column, its first.
                const topRight = atTopRight && (horizontal ? index === last : index === 0);
                return (
                    <React.Fragment key={childKey(child)}>
                        {index > 0 && (
                            <div
                                role="separator"
                                aria-orientation={horizontal ? 'vertical' : 'horizontal'}
                                onPointerDown={e => onDividerPointerDown(index - 1, e)}
                                className={cn(
                                    'relative z-20 flex-none select-none',
                                    horizontal ? 'w-px cursor-col-resize' : 'h-px cursor-row-resize',
                                    resizing ? 'bg-primary/60' : 'bg-border hover:bg-primary/40 transition-colors'
                                )}
                            >
                                {/* Wider hit area than the hairline it draws. */}
                                <div className={cn('absolute', horizontal ? '-left-1 -right-1 top-0 bottom-0' : '-top-1 -bottom-1 left-0 right-0')} />
                            </div>
                        )}
                        <div className="min-h-0 min-w-0 flex-none overflow-hidden" style={{ flexBasis: `${(ratios[index] ?? 0) * 100}%` }}>
                            {isSplitBranch(child) ? (
                                <SplitBranchFrame
                                    branch={child}
                                    pathKey={pathKeyOf([...pathFromKey(pathKey), start + index])}
                                    routedId={routedId}
                                    atTopRight={topRight}
                                    onRatiosSettled={onRatiosSettled}
                                    registerBranch={registerBranch}
                                    renderLeaf={renderLeaf}
                                />
                            ) : (
                                renderLeaf(child, topRight)
                            )}
                        </div>
                    </React.Fragment>
                );
            })}
            {/* While dragging a divider, keep the panes' own surfaces from swallowing the pointer. */}
            {resizing && <div className="fixed inset-0 z-50" style={{ cursor: horizontal ? 'col-resize' : 'row-resize' }} />}
        </div>
    );
}

/** A slim title row with the close control, above the split conversation. */
function SecondaryPaneFrame({
    threadId,
    underRail,
    onClose,
    actions,
    headerClassName,
    children,
}: {
    threadId: string;
    underRail: boolean;
    onClose: () => void;
    actions?: ReactNode;
    headerClassName?: string;
    children: ReactNode;
}) {
    const { t } = useTranslation();
    const { threads } = useThreads(true);
    const title = threads.find(thread => thread.id === threadId)?.title ?? '';
    return (
        <div className="flex h-full min-h-0 flex-col" data-chat-split-pane={threadId}>
            {/* A pane under the floating artifact rail (fixed, top-14, ~44px from the window edge)
                steps its close control left of that strip instead of hiding beneath it. */}
            <div className={cn('flex h-9 flex-none items-center gap-2 pl-3', underRail ? 'pr-12' : 'pr-2', headerClassName)}>
                <span className="min-w-0 flex-1 truncate text-left text-sm text-muted-foreground">{title}</span>
                {actions}
                <Button variant="ghost" size="icon-xs" onClick={onClose} aria-label={t('chat.splitPane.close')} title={t('chat.splitPane.close')}>
                    <X className="size-3.5" />
                </Button>
            </div>
            <div className="min-h-0 flex-1">{children}</div>
        </div>
    );
}

const noop = () => {};
const asyncNoop = async () => {};

/**
 * The artifact contexts as the split pane sees them: reading closed and
 * unbound, writing nowhere. The rail is a window-wide surface owned by the
 * routed pane; a second pane must neither rebind it nor lay itself out
 * around it.
 */
function DetachedArtifactContexts({ children }: { children: ReactNode }) {
    const workspace = useContext(ArtifactWorkspaceContext);
    const panel = useContext(ArtifactPanelContext);
    const detachedWorkspace = useMemo(
        () =>
            workspace && {
                ...workspace,
                isFocusMode: false,
                setFocusMode: noop,
                workspaceId: null,
                workspacePath: null,
                isArtifactModeEnabled: false,
                threadId: null,
                isOpen: false,
                setIsOpen: noop,
                setSidebarPinned: noop,
                userDismissedSidebar: false,
                width: 0,
                setWidth: noop,
                isResizing: false,
                setIsResizing: noop,
                resetWidth: noop,
                activeTab: 'files' as const,
                setActiveTab: noop,
                fileTree: [],
                isLoadingFiles: false,
                selectedFilePath: null,
                selectedFileRevision: 0,
                presentationProgress: null,
                setPresentationProgress: noop,
                isExternalFile: false,
                selectedFileMissing: false,
                setExplorerCollapsed: noop,
                selectFile: noop,
                closeFile: noop,
                revealPath: noop,
                revealPathRequest: null,
                refreshFileTree: asyncNoop,
                setShowHiddenFiles: noop,
                selectedFileContent: null,
                selectedFileLanguage: null,
                isLoadingFileContent: false,
                selectedFileSize: null,
                selectedFileTooLarge: false,
                selectedFileTruncated: false,
                loadSelectedFileAnyway: noop,
                streamingFiles: [],
                updateStreamingFile: noop,
                removeStreamingFile: noop,
                clearStreamingFiles: noop,
                previewServer: null,
                startPreview: asyncNoop,
                stopPreview: asyncNoop,
                terminalSessions: [],
                activeTerminalId: null,
                createTerminal: async () => null,
                killTerminal: asyncNoop,
                setActiveTerminal: noop,
                initWorkspace: asyncNoop,
                cleanup: noop,
                sendMessage: null,
                setSendMessage: noop,
                isGenerating: false,
                setIsGenerating: noop,
            },
        [workspace]
    );
    const detachedPanel = useMemo(
        () =>
            panel && {
                ...panel,
                isOpen: false,
                setIsOpen: noop,
                width: 0,
                setWidth: noop,
                isResizing: false,
                setIsResizing: noop,
                resetWidth: noop,
                activeArtifactId: null,
                setActiveArtifactId: noop,
                artifacts: [],
                addArtifact: noop,
                addArtifacts: noop,
                removeArtifact: noop,
                clearArtifacts: noop,
                openArtifact: noop,
                userDismissed: false,
            },
        [panel]
    );
    return (
        <ArtifactWorkspaceContext.Provider value={detachedWorkspace}>
            <ArtifactPanelContext.Provider value={detachedPanel}>{children}</ArtifactPanelContext.Provider>
        </ArtifactWorkspaceContext.Provider>
    );
}
