import React, { useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useParams } from 'react-router-dom';
import { Provider as JotaiProvider } from 'jotai';
import { useTranslation } from 'react-i18next';
import { X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { maxPanesFor, normalizeRatios, resizeSplitRatios, visiblePaneRange, type ChatSplitGroup, type ChatSplitSide } from '@/lib/chatSplit';
import { getChatSplitGroupStore, groupOf, insertPane, removePane, setGroupRatios } from '@/lib/chatSplitGroups';
import { useChatSplitGroups } from '@/hooks/useChatSplitGroups';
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

/**
 * The routed conversation plus the panes grouped with it. Each split pane is
 * a full conversation — its own history and composer — the way a split
 * editor holds several files, lined up along one axis in the group's order.
 *
 * A split pane runs the same ChatLayout + Chat code as the routed one and
 * reads its thread from ThreadPaneContext instead of the URL. It gets its own
 * jotai store so per-pane UI atoms (composer draft, scroll, selection) stay
 * apart, and detached artifact contexts so it never rebinds the window-wide
 * rail. The one thing all panes share is the server-fed thread cache.
 */
export const ChatSplitHost = React.memo(function ChatSplitHost({ children, secondary: secondaryTree }: ChatSplitHostProps) {
    const { threadId: routeThreadId } = useParams<{ threadId: string }>();
    const groups = useChatSplitGroups();
    const { threads, isLoading: threadsLoading } = useThreads(true);

    // The window shows the routed thread's remembered group: opening any
    // member brings the whole group back in the same order, and a thread in
    // no group shows alone. That is also how navigating onto a split pane's
    // own thread resolves — the panes stay put and the routed role moves.
    const group = routeThreadId ? groupOf(groups, routeThreadId) : null;
    // How many panes fit along the axis, measured by the frame; two until it has measured.
    const [capacity, setCapacity] = useState(2);

    const dropThread = useCallback((anchorThreadId: string, threadId: string, side: ChatSplitSide) => {
        const store = getChatSplitGroupStore();
        store.set(insertPane(store.get(), anchorThreadId, threadId, side));
    }, []);
    const closePane = useCallback((threadId: string) => {
        const store = getChatSplitGroupStore();
        store.set(removePane(store.get(), threadId));
    }, []);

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
        if (!group || threadsLoading || threads.length === 0) return;
        const known = new Set(threads.map(thread => thread.id));
        for (const pane of group.panes) {
            if (!known.has(pane)) closePane(pane);
        }
    }, [group, threads, threadsLoading, closePane]);

    // When the window has shrunk under the group (a rail opened, say), only
    // as many panes as fit show, the routed one always among them; the group
    // keeps its members and the rest return with the room.
    const routedAt = group ? group.panes.indexOf(routeThreadId ?? '') : -1;
    const [start, end] = group ? visiblePaneRange(group.panes.length, routedAt, capacity) : [0, 0];
    const fullRatios = useMemo(() => (group ? normalizeRatios(group.ratios, group.panes.length) : []), [group]);
    const visibleRatios = useMemo(() => normalizeRatios(fullRatios.slice(start, end), end - start), [fullRatios, start, end]);
    const rememberRatios = useCallback(
        (settled: number[]) => {
            if (!routeThreadId || settled.length !== end - start) return;
            // The visible panes keep their combined share; only how they divide it changes.
            const share = fullRatios.slice(start, end).reduce((acc, r) => acc + r, 0);
            const merged = fullRatios.map((r, i) => (i >= start && i < end ? settled[i - start] * share : r));
            const store = getChatSplitGroupStore();
            store.set(setGroupRatios(store.get(), routeThreadId, merged));
        },
        [routeThreadId, fullRatios, start, end]
    );

    const canAddPane = !group || group.panes.length < capacity;
    const primaryPane = useMemo<ThreadPaneContextValue>(
        () => ({ threadId: undefined, secondary: false, group, canAddPane, dropThread, closePane }),
        [group, canAddPane, dropThread, closePane]
    );

    if (!group || !routeThreadId) {
        return <ThreadPaneContext.Provider value={primaryPane}>{children}</ThreadPaneContext.Provider>;
    }

    const visible: ChatSplitGroup = { axis: group.axis, panes: group.panes.slice(start, end), ratios: visibleRatios };
    const last = visible.panes.length - 1;
    const panes = visible.panes.map((threadId, index) => {
        if (threadId === routeThreadId) {
            return (
                <ThreadPaneContext.Provider key={threadId} value={primaryPane}>
                    {children}
                </ThreadPaneContext.Provider>
            );
        }
        // A right-hand (or top) pane sits under the floating artifact rail.
        const underRail = group.axis === 'row' ? index === last : index === 0;
        return (
            <SplitPane
                key={threadId}
                threadId={threadId}
                group={group}
                canAddPane={canAddPane}
                dropThread={dropThread}
                closePane={closePane}
                underRail={underRail}
            >
                {secondaryTree}
            </SplitPane>
        );
    });

    return (
        <SplitFrame group={visible} onRatiosSettled={rememberRatios} onCapacityChange={setCapacity}>
            {panes}
        </SplitFrame>
    );
});

/** One split pane: its own context, store and artifact detachment around the shared tree. */
function SplitPane({
    threadId,
    group,
    canAddPane,
    dropThread,
    closePane,
    underRail,
    children,
}: {
    threadId: string;
    group: ChatSplitGroup;
    canAddPane: boolean;
    dropThread: ThreadPaneContextValue['dropThread'];
    closePane: ThreadPaneContextValue['closePane'];
    underRail: boolean;
    children: ReactNode;
}) {
    const pane = useMemo<ThreadPaneContextValue>(
        () => ({ threadId, secondary: true, group, canAddPane, dropThread, closePane }),
        [threadId, group, canAddPane, dropThread, closePane]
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

/** The panes in the group's order with a divider between each pair; `children[i]` shows `group.panes[i]`. */
function SplitFrame({
    group,
    onRatiosSettled,
    onCapacityChange,
    children,
}: {
    /** The panes on show, with the shares they start from. */
    group: ChatSplitGroup;
    onRatiosSettled: (ratios: number[]) => void;
    onCapacityChange: (capacity: number) => void;
    children: ReactNode[];
}) {
    const horizontal = group.axis === 'row';
    const count = group.panes.length;
    const containerRef = useRef<HTMLDivElement | null>(null);
    // Each pane's share of the axis, local while a divider moves; a different
    // pane list starts over from the group's shares without remounting the
    // panes that stay.
    const paneKey = group.panes.join('|');
    const [shares, setShares] = useState(() => ({ key: paneKey, ratios: normalizeRatios(group.ratios, count) }));
    // The latest shares, readable from the pointer handlers without waiting for a render.
    const ratiosRef = useRef(shares.ratios);
    if (shares.key !== paneKey) {
        const next = { key: paneKey, ratios: normalizeRatios(group.ratios, count) };
        ratiosRef.current = next.ratios;
        setShares(next);
    }
    const ratios = shares.key === paneKey ? shares.ratios : ratiosRef.current;
    const paneKeyRef = useRef(paneKey);
    paneKeyRef.current = paneKey;
    const setRatios = (next: number[]) => setShares({ key: paneKeyRef.current, ratios: next });
    const [resizing, setResizing] = useState(false);

    // Room along the axis decides how many panes the window takes.
    useLayoutEffect(() => {
        const container = containerRef.current;
        if (!container) return;
        const measure = () => {
            const rect = container.getBoundingClientRect();
            onCapacityChange(maxPanesFor(horizontal ? rect.width : rect.height, MIN_PANE_PX));
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(container);
        return () => observer.disconnect();
    }, [horizontal, onCapacityChange]);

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
                onRatiosSettled(ratiosRef.current);
                window.removeEventListener('pointermove', move);
                window.removeEventListener('pointerup', up);
                window.removeEventListener('pointercancel', up);
            };
            window.addEventListener('pointermove', move);
            window.addEventListener('pointerup', up);
            window.addEventListener('pointercancel', up);
        },
        [horizontal, onRatiosSettled]
    );

    const paneClass = 'min-h-0 min-w-0 flex-none overflow-hidden';
    return (
        <div ref={containerRef} className={cn('flex h-full min-h-0 min-w-0', horizontal ? 'flex-row' : 'flex-col', resizing && 'select-none')}>
            {children.map((pane, index) => (
                <React.Fragment key={group.panes[index]}>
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
                    <div className={paneClass} style={{ flexBasis: `${(ratios[index] ?? 0) * 100}%` }}>
                        {pane}
                    </div>
                </React.Fragment>
            ))}
            {/* While dragging a divider, keep the panes' own surfaces from swallowing the pointer. */}
            {resizing && <div className="fixed inset-0 z-50" style={{ cursor: horizontal ? 'col-resize' : 'row-resize' }} />}
        </div>
    );
}

/** A slim title row with the close control, above the split conversation. */
function SecondaryPaneFrame({ threadId, underRail, onClose, children }: { threadId: string; underRail: boolean; onClose: () => void; children: ReactNode }) {
    const { t } = useTranslation();
    const { threads } = useThreads(true);
    const title = threads.find(thread => thread.id === threadId)?.title ?? '';
    return (
        <div className="flex h-full min-h-0 flex-col" data-chat-split-pane={threadId}>
            {/* A pane under the floating artifact rail (fixed, top-14, ~44px from the window edge)
                steps its close control left of that strip instead of hiding beneath it. */}
            <div className={cn('flex h-9 flex-none items-center gap-2 pl-3', underRail ? 'pr-12' : 'pr-2')}>
                <span className="min-w-0 flex-1 truncate text-left text-sm text-muted-foreground">{title}</span>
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
