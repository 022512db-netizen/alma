import React, { useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useParams } from 'react-router-dom';
import { Provider as JotaiProvider, useAtom } from 'jotai';
import { useTranslation } from 'react-i18next';
import { X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { chatSplitAtom } from '@/atoms/chatSplit';
import { clampSplitRatio, type ChatSplit, type ChatSplitSide } from '@/lib/chatSplit';
import { getChatSplitPairStore, pairThreads, setPairRatio, unpairThread } from '@/lib/chatSplitPairs';
import { useChatSplitPairs } from '@/hooks/useChatSplitPairs';
import { ThreadPaneContext, type ThreadPaneContextValue } from '@/contexts/threadPaneContextDef';
import { ArtifactPanelContext } from '@/contexts/artifactPanelContextDef';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import type { BroadcastMessage } from '@/services';
import { useThreads } from '@/hooks/useThreads';

/** Neither pane may shrink under this (px) along the split axis. */
const MIN_PANE_PX = 280;

interface ChatSplitHostProps {
    /** The routed pane. */
    children: ReactNode;
    /** The split pane's tree: a ChatLayout around the route's <Chat />. Keep its identity stable. */
    secondary: ReactNode;
}

/**
 * Hosts the routed conversation and, once a thread has been dropped on one of
 * its edges, a second conversation beside or under it — a full pane with its
 * own history and composer, the way a split editor holds two files.
 *
 * The split pane runs the same ChatLayout + Chat code as the routed one and
 * differs only in what surrounds it: its own jotai store, so the composer
 * hand-offs (`@` inserts, quotes, prefills) of the two panes never cross, and
 * detached artifact contexts, so it never binds the window's one artifact
 * rail to its thread.
 */
export const ChatSplitHost = React.memo(function ChatSplitHost({ children, secondary: secondaryTree }: ChatSplitHostProps) {
    const [split, setSplit] = useAtom(chatSplitAtom);
    const { threadId: routeThreadId } = useParams<{ threadId: string }>();
    const pairs = useChatSplitPairs();
    const { threads, isLoading: threadsLoading } = useThreads(true);

    // The split is the routed thread's remembered pairing: opening a thread
    // brings its partner back on the side it was dropped on, opening the
    // partner brings this one back mirrored, and a thread without a partner
    // shows alone. That is also how navigating onto the split's own thread
    // resolves — the two swap roles instead of folding.
    useEffect(() => {
        const pair = routeThreadId ? pairs[routeThreadId] : undefined;
        const next: ChatSplit | null = pair ? { threadId: pair.partnerId, side: pair.side } : null;
        setSplit(prev => (sameSplit(prev, next) ? prev : next));
    }, [pairs, routeThreadId, setSplit]);

    // Changing the split from a pane (drop, swap, close) rewrites the pairing
    // on both ends; the effect above then settles the panes from it.
    const applySplit = useCallback(
        (next: ChatSplit | null) => {
            const store = getChatSplitPairStore();
            if (routeThreadId) {
                store.set(next ? pairThreads(store.get(), routeThreadId, next.threadId, next.side) : unpairThread(store.get(), routeThreadId));
            }
            setSplit(prev => (sameSplit(prev, next) ? prev : next));
        },
        [routeThreadId, setSplit]
    );

    // A deleted thread leaves nothing to show — and nothing to remember.
    useEffect(() => {
        return chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type !== 'thread_deleted') return;
            const data = message.data as { id?: string };
            if (!data?.id) return;
            const store = getChatSplitPairStore();
            store.set(unpairThread(store.get(), data.id));
        });
    }, []);
    // A partner deleted while this window was elsewhere: drop the pairing once
    // the full thread list is in and does not know it.
    useEffect(() => {
        if (!split || threadsLoading || threads.length === 0) return;
        if (threads.some(thread => thread.id === split.threadId)) return;
        const store = getChatSplitPairStore();
        store.set(unpairThread(store.get(), split.threadId));
        setSplit(null);
    }, [split, threads, threadsLoading, setSplit]);

    const rememberRatio = useCallback(
        (ratio: number) => {
            if (!routeThreadId) return;
            const store = getChatSplitPairStore();
            store.set(setPairRatio(store.get(), routeThreadId, ratio));
        },
        [routeThreadId]
    );
    const initialRatio = (routeThreadId && pairs[routeThreadId]?.ratio) || 0.5;

    const primaryPane = useMemo<ThreadPaneContextValue>(() => ({ threadId: undefined, secondary: false, split, setSplit: applySplit }), [split, applySplit]);
    const secondaryPane = useMemo<ThreadPaneContextValue | null>(
        () => (split ? { threadId: split.threadId, secondary: true, split, setSplit: applySplit } : null),
        [split, applySplit]
    );

    if (!split || !secondaryPane) {
        return <ThreadPaneContext.Provider value={primaryPane}>{children}</ThreadPaneContext.Provider>;
    }

    return (
        <SplitFrame key={`${routeThreadId ?? ''}:${split.threadId}`} split={split} initialRatio={initialRatio} onRatioSettled={rememberRatio}>
            <ThreadPaneContext.Provider value={primaryPane}>{children}</ThreadPaneContext.Provider>
            <ThreadPaneContext.Provider value={secondaryPane}>
                <JotaiProvider>
                    <DetachedArtifactContexts>
                        <SecondaryPaneFrame threadId={split.threadId} side={split.side} onClose={() => applySplit(null)}>
                            {secondaryTree}
                        </SecondaryPaneFrame>
                    </DetachedArtifactContexts>
                </JotaiProvider>
            </ThreadPaneContext.Provider>
        </SplitFrame>
    );
});

function sameSplit(a: ChatSplit | null, b: ChatSplit | null): boolean {
    return a === b || (!!a && !!b && a.threadId === b.threadId && a.side === b.side);
}

/** Two panes and the divider between them; `children` = [primary, secondary]. */
function SplitFrame({
    split,
    initialRatio,
    onRatioSettled,
    children,
}: {
    split: ChatSplit;
    initialRatio: number;
    onRatioSettled: (ratio: number) => void;
    children: [ReactNode, ReactNode];
}) {
    const [primary, secondary] = children;
    const horizontal = split.side === 'left' || split.side === 'right';
    // The split pane comes first on the left and on top.
    const secondaryFirst = split.side === 'left' || split.side === 'top';
    const containerRef = useRef<HTMLDivElement | null>(null);
    // Fraction of the axis the PRIMARY pane takes.
    const [ratio, setRatio] = useState(() => (initialRatio > 0 && initialRatio < 1 ? initialRatio : 0.5));
    // The latest ratio, readable from the pointer handlers without waiting for a render.
    const ratioRef = useRef(ratio);
    const [resizing, setResizing] = useState(false);

    const onDividerPointerDown = useCallback(
        (e: React.PointerEvent<HTMLDivElement>) => {
            if (e.button !== 0) return;
            const container = containerRef.current;
            if (!container) return;
            e.preventDefault();
            e.currentTarget.setPointerCapture(e.pointerId);
            setResizing(true);
            const rect = container.getBoundingClientRect();
            const total = horizontal ? rect.width : rect.height;
            const move = (ev: PointerEvent) => {
                const along = horizontal ? ev.clientX - rect.left : ev.clientY - rect.top;
                const firstFraction = along / total;
                const next = clampSplitRatio(secondaryFirst ? 1 - firstFraction : firstFraction, total, MIN_PANE_PX);
                ratioRef.current = next;
                setRatio(next);
            };
            const up = () => {
                setResizing(false);
                onRatioSettled(ratioRef.current);
                window.removeEventListener('pointermove', move);
                window.removeEventListener('pointerup', up);
                window.removeEventListener('pointercancel', up);
            };
            window.addEventListener('pointermove', move);
            window.addEventListener('pointerup', up);
            window.addEventListener('pointercancel', up);
        },
        [horizontal, secondaryFirst, onRatioSettled]
    );

    const primaryStyle = { flexBasis: `${ratio * 100}%` };
    const secondaryStyle = { flexBasis: `${(1 - ratio) * 100}%` };
    const paneClass = 'min-h-0 min-w-0 flex-none overflow-hidden';
    const divider = (
        <div
            role="separator"
            aria-orientation={horizontal ? 'vertical' : 'horizontal'}
            onPointerDown={onDividerPointerDown}
            className={cn(
                'relative z-20 flex-none select-none',
                horizontal ? 'w-px cursor-col-resize' : 'h-px cursor-row-resize',
                resizing ? 'bg-primary/60' : 'bg-border hover:bg-primary/40 transition-colors'
            )}
        >
            {/* Wider hit area than the hairline it draws. */}
            <div className={cn('absolute', horizontal ? '-left-1 -right-1 top-0 bottom-0' : '-top-1 -bottom-1 left-0 right-0')} />
        </div>
    );

    return (
        <div ref={containerRef} className={cn('flex h-full min-h-0 min-w-0', horizontal ? 'flex-row' : 'flex-col', resizing && 'select-none')}>
            {secondaryFirst ? (
                <>
                    <div className={paneClass} style={secondaryStyle}>
                        {secondary}
                    </div>
                    {divider}
                    <div className={paneClass} style={primaryStyle}>
                        {primary}
                    </div>
                </>
            ) : (
                <>
                    <div className={paneClass} style={primaryStyle}>
                        {primary}
                    </div>
                    {divider}
                    <div className={paneClass} style={secondaryStyle}>
                        {secondary}
                    </div>
                </>
            )}
            {/* While dragging the divider, keep the panes' own surfaces from swallowing the pointer. */}
            {resizing && <div className="fixed inset-0 z-50" style={{ cursor: horizontal ? 'col-resize' : 'row-resize' }} />}
        </div>
    );
}

/** A slim title row with the close control, above the split conversation. */
function SecondaryPaneFrame({ threadId, side, onClose, children }: { threadId: string; side: ChatSplitSide; onClose: () => void; children: ReactNode }) {
    const { t } = useTranslation();
    const { threads } = useThreads(true);
    const title = threads.find(thread => thread.id === threadId)?.title ?? '';
    return (
        <div className="flex h-full min-h-0 flex-col" data-chat-split-pane={threadId}>
            {/* A right-hand or top pane sits under the floating artifact rail (fixed, top-14, ~44px from the
                window edge), so its close control steps left of that strip instead of hiding beneath it. */}
            <div className={cn('flex h-9 flex-none items-center gap-2 pl-3', side === 'right' || side === 'top' ? 'pr-12' : 'pr-2')}>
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
