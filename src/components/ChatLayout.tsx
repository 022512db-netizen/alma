import React, { createContext, useContext, useState, useEffect, useLayoutEffect, useCallback, useRef, useMemo, startTransition } from 'react';
import useSWR, { useSWRConfig } from 'swr';
import { Layout } from '@/components/Layout';
import { ChatSplitHost } from '@/components/ChatSplitHost';
import { useThreadPane, useThreadPaneId } from '@/contexts/useThreadPane';
import { newChatThreadManager as chatThreadManager, ChatThreadWithMessages, ChatThread, ChatMessage } from '@/lib/newChatThreads';
import { BroadcastMessage, workspaceApiClient, chatApiClient } from '@/services';
import { deltaAccumulator } from '@/lib/deltaAccumulator';
import {
    addTombstone,
    applyCacheMetadata,
    decideSnapshotApplication,
    findIllegitimatelyLostMessages,
    isActiveNewChatHandshake,
    isGenuineEntryFetch,
    markLiveWrite,
    mergeMessageIntoThread,
    reconcileSnapshot,
    restoreLostMessages,
} from '@/lib/threadStateLedger';
import { filterSubagentsByParentMessage, isInActivePath, shouldApplyStreamingMessageUpdate } from '@/lib/threadEventGates';
import { shouldSyncThreadModelSelection } from '@/lib/threadModelSelection';
import { subagentAccumulator, type LiveSubagentSnapshot } from '@/lib/subagentAccumulator';
import posthog from 'posthog-js';
import { AnalyticsEvents } from '@/hooks/useAnalytics';
import { ptcLiveCalls } from '@/lib/ptcLiveCalls';
import type { PtcInnerCall } from '@/components/ai-elements/tool';
import { parseTaskIdFromSubagentMessageId, subagentRunKey } from '@/lib/subagentMessageUtils';
import type { MessageDeltaPayload, SubagentMessage, SubagentMessageAddedPayload, SubagentStreamPayload } from '@/types/streaming';
import { useProvidersWithSync } from '@/hooks/useProvidersWithSync';
import { useModelsWithSync, useModelUsage, useSettings } from '@/hooks';
import { MESSAGE_SMOKE_DURATION_MS } from '@/constants/animations';
import { ArtifactPanel } from '@/components/artifacts';
import { ArtifactSidebar } from '@/components/artifacts/ArtifactSidebar';
import { useArtifactPanelContext } from '@/contexts/useArtifactPanelContext';
import { ThreadResourcesButton } from '@/components/ThreadResources/ThreadResourcesButton';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { createJoinableThreadFetch } from '@/lib/threadFetchJoin';

/** Minimum spacing between streaming-delta commits into React state (~25 Hz). See deltaFlushTimerRef. */
const DELTA_FLUSH_MIN_INTERVAL_MS = 40;

// Threads shown in a split pane right now. The routed ChatLayout feeds the
// module-level delta accumulator for every thread EXCEPT these (so background
// threads still accumulate while you are elsewhere); a split pane feeds only
// its own. One feeder per thread — tool_output_streaming deltas carry no
// replay guard and would double up otherwise.
const secondaryPaneThreadIds = new Set<string>();

// SWR fetcher for thread data. The result is stamped with the fetch START
// time so the ledger's recency fence can tell genuine server snapshots from
// cache-originated objects (pre-warms / flag patches carry no stamp) and can
// refuse to drop messages streamed in after the fetch was requested.
type FetchStampedThread = ChatThreadWithMessages & { __fetchRequestedAt?: number };
let threadSnapshotClock = 0;

// Date.now() can return the same value for several operations in one millisecond.
// A strictly increasing epoch-compatible stamp lets a route-entry fence prove
// that a snapshot was requested AFTER this particular thread navigation, while
// remaining comparable with the ledger's Date.now()-based live-write times.
const nextThreadSnapshotStamp = (): number => {
    threadSnapshotClock = Math.max(Date.now(), threadSnapshotClock + 1);
    return threadSnapshotClock;
};

const fetchThreadNow = async (id: string, requestedAt: number): Promise<FetchStampedThread | null> => {
    let thread: FetchStampedThread | null;
    try {
        // Deliberately NOT chatThreadManager.getThread: the manager swallows
        // every failure into `undefined`, which resolved this fetcher with
        // null — SWR saw a SUCCESS, so it never error-retried, and with
        // revalidateIfStale:false nothing ever fetched again. One transient
        // API hiccup at route entry became a permanent "Loading..." screen
        // (and the auto-submit guard never fired, leaving 0-message "New
        // Chat" husks). A missing thread is data; a failed transport must
        // REJECT so SWR's retry machinery owns the recovery.
        thread = (await chatApiClient.getThread(id)) as FetchStampedThread;
    } catch (error) {
        if (error instanceof Error && /thread not found/i.test(error.message)) return null;
        throw error;
    }
    if (thread) {
        thread.__fetchRequestedAt = requestedAt;
    }
    return thread ?? null;
};

// `fetchThread(id, fence)` may join a fetch already in flight that was
// requested after `fence`; see createJoinableThreadFetch.
const fetchThread = createJoinableThreadFetch<FetchStampedThread | null>(nextThreadSnapshotStamp, (id, requestedAt) =>
    id ? fetchThreadNow(id, requestedAt) : Promise.resolve(null)
);

const findLastMessageIndex = (messages: ChatMessage[], predicate: (message: ChatMessage) => boolean): number => {
    for (let i = messages.length - 1; i >= 0; i--) {
        if (predicate(messages[i])) return i;
    }
    return -1;
};

interface ChatLayoutProps {
    children: React.ReactNode;
}

export function ChatLayout({ children }: ChatLayoutProps) {
    const threadId = useThreadPaneId();
    // A split pane (a thread dropped beside the routed one) runs this same data
    // layer for its own thread, bare: no window chrome, no artifact rail
    // binding, and it feeds the module accumulators only for its own thread.
    const secondary = useThreadPane()?.secondary ?? false;
    const { settings } = useSettings();
    const { providers } = useProvidersWithSync();
    const { recordModelUsage } = useModelUsage();
    const { clearArtifacts } = useArtifactPanelContext();
    const { initWorkspace, cleanup: cleanupWorkspace, workspaceId: artifactBoundWorkspaceId, threadId: artifactBoundThreadId } = useArtifactWorkspaceContext();
    const { cache, mutate: mutateThreadCache } = useSWRConfig();
    // A cached thread object is not proof that its message list is current. On
    // every route entry, require a fetch stamped after this fence before a cache
    // snapshot may seed an otherwise-empty live state. This closes the remaining
    // A -> B switch race where an old one-message cache briefly became B's source
    // of truth and the composer could submit against it.
    const threadEntryFenceRef = useRef<{ threadId: string | undefined; stamp: number } | null>(null);
    if (!threadEntryFenceRef.current || threadEntryFenceRef.current.threadId !== threadId) {
        threadEntryFenceRef.current = { threadId, stamp: nextThreadSnapshotStamp() };
    }
    // Initialize currentThread from the SWR cache when available so the very
    // first render after navigation (e.g. from new-chat in src/pages/Main.tsx,
    // which pre-warms the cache before navigate) already has thread data and
    // Chat.tsx skips its "Loading..." screen — eliminating the post-animation
    // flash.
    const [currentThread, setCurrentThread] = useState<ChatThreadWithMessages | null>(() => {
        if (!threadId) return null;
        const entry = cache.get(`thread-${threadId}`);
        const cached = (entry as { data?: ChatThreadWithMessages } | undefined)?.data;
        const isNewChatHandshake = isActiveNewChatHandshake(threadId, threadEntryFenceRef.current!.stamp, cached);
        return cached && cached.id === threadId && isNewChatHandshake ? cached : null;
    });
    const currentThreadRef = useRef<ChatThreadWithMessages | null>(currentThread);
    // Fence for the swrThread effect: remembers the last genuine server fetch
    // (see fetchThread's __fetchRequestedAt stamp) that was reconciled into state.
    const lastAppliedFetchStampRef = useRef<Map<string, number>>(new Map());
    // Previous committed thread, for the vanish guard effect below.
    const vanishGuardPrevRef = useRef<ChatThreadWithMessages | null>(null);
    const { models } = useModelsWithSync();
    // Hydrate the selected model synchronously from the pre-warmed thread cache
    // for the SAME reason currentThread is (above). Without this, selectedModel
    // starts undefined and is only filled by effects AFTER first paint — so the
    // brand-new composer on Chat renders one frame with an empty model, which
    // strips supportsTools/supportsReasoning and hides the Workspace/Tools/Skills/
    // Reasoning buttons (and disables the textarea). Then the effects fire and the
    // buttons pop back in. Against the composer that just slid down from Main
    // (which had the model set the whole time, full toolbar), that pop-in reads as
    // the composer "flashing / re-mounting" the instant it lands. Seeding the model
    // from the cached thread here makes the first Chat paint identical to Main's
    // landed composer, so the cross-route hand-off is seamless.
    const [selectedModel, setSelectedModel] = useState<string | undefined>(() => {
        if (!threadId) return undefined;
        const entry = cache.get(`thread-${threadId}`);
        const cached = (entry as { data?: ChatThreadWithMessages } | undefined)?.data;
        return cached && cached.id === threadId ? cached.model || undefined : undefined;
    });
    // Keep the user's explicit Composer choice separate from the persisted
    // thread model. Metadata-only SWR patches carry the latter and must not
    // replay it over a newer local choice (notably when regenerate flips only
    // `isGenerating`). Refs are updated synchronously so a cache event in the
    // same click turn cannot race the React state commit.
    const selectedModelRef = useRef(selectedModel);
    const selectedModelThreadIdRef = useRef(threadId);
    const userModelOverrideThreadIdRef = useRef<string>();
    selectedModelRef.current = selectedModel;
    const [isLoading, setIsLoading] = useState(false);
    const [showBottomShadow, setShowBottomShadow] = useState(false);
    const [deletingMessageIds, setDeletingMessageIds] = useState<Set<string>>(new Set());
    const deletionSnapshotsRef = useRef<Map<string, { message: ChatMessage; index: number; threadId: string }>>(new Map());
    const deletionTimersRef = useRef<Record<string, number>>({});
    const [workspaceName, setWorkspaceName] = useState<string | null>(null);
    const [workspacePath, setWorkspacePath] = useState<string | null>(null);
    const [workspaceIsWorktree, setWorkspaceIsWorktree] = useState(false);
    const [workspaceIsSession, setWorkspaceIsSession] = useState(false);

    // Track subagent messages by taskId
    const [subagentMessages, setSubagentMessages] = useState<Map<string, SubagentMessage>>(new Map());

    // Track previous threadId to only cleanup on actual thread changes
    const prevThreadIdRef = useRef<string | undefined>(threadId);
    const threadIdRef = useRef<string | undefined>(threadId);
    threadIdRef.current = threadId;

    // Track the current active path to filter streaming events during version switches.
    // Uses a Set for O(1) membership checks; high-frequency delta/streaming events
    // hit this on every event, so includes() on a long array shows up under load.
    // The list is kept alongside the set so we can preserve order for fallback lookups.
    const activePathRef = useRef<{ list: string[]; set: Set<string> }>({ list: [], set: new Set() });
    const setActivePath = useCallback((ids: string[]) => {
        activePathRef.current = { list: ids, set: new Set(ids) };
    }, []);

    const messageIndexByIdRef = useRef<Map<string, number>>(new Map());
    const rebuildMessageIndex = useCallback((messages: ChatMessage[]) => {
        const next = new Map<string, number>();
        messages.forEach((message, index) => {
            next.set(message.id, index);
        });
        messageIndexByIdRef.current = next;
    }, []);
    const findMessageIndex = useCallback((messages: ChatMessage[], messageId: string) => {
        const cached = messageIndexByIdRef.current.get(messageId);
        if (cached !== undefined && messages[cached]?.id === messageId) {
            return cached;
        }
        return messages.findIndex(message => message.id === messageId);
    }, []);

    // Batch delta updates using requestAnimationFrame to avoid render queue buildup
    // This is especially important for large Write tool content
    const pendingDeltaUpdatesRef = useRef<Map<string, ChatMessage>>(new Map());
    const rafIdRef = useRef<number | null>(null);
    // Flushes are additionally coalesced to at most one React commit per
    // DELTA_FLUSH_MIN_INTERVAL_MS. Every flush replaces `currentThread`, which
    // re-renders the whole Chat tree; on a 120 Hz display a fast provider
    // (200+ deltas/s) would otherwise drive that at ~120 commits/s and saturate
    // the main thread (profiled: React render loops alone ate ~60% of wall time
    // while streaming). The smoother inside <Response> already buffers text
    // arrivals and paces the reveal, so batching arrivals to ~25 Hz is invisible
    // on screen but cuts the per-second render work roughly 5×.
    const deltaFlushTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const lastDeltaFlushAtRef = useRef(0);

    // Subagent updates get the same treatment. Each `setSubagentMessages` hands
    // a fresh Map to every visible ChatMessageCard, so committing per delta
    // batch — with four subagents streaming, hundreds of times a second — was
    // the "app freezes while parallel subagents run" report: every commit
    // re-rendered every card on screen, not just the one whose transcript
    // moved. Collapse to ≤25 Hz and let React treat it as low priority.
    const pendingSubagentUpdatesRef = useRef<Map<string, SubagentMessage>>(new Map());
    const subagentRafIdRef = useRef<number | null>(null);
    const subagentFlushTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const lastSubagentFlushAtRef = useRef(0);

    const cancelPendingSubagentFlush = useCallback(() => {
        pendingSubagentUpdatesRef.current.clear();
        if (subagentRafIdRef.current !== null) {
            cancelAnimationFrame(subagentRafIdRef.current);
            subagentRafIdRef.current = null;
        }
        if (subagentFlushTimerRef.current !== null) {
            clearTimeout(subagentFlushTimerRef.current);
            subagentFlushTimerRef.current = null;
        }
    }, []);

    const queueSubagentUpdate = useCallback((subagent: SubagentMessage) => {
        pendingSubagentUpdatesRef.current.set(subagentRunKey(subagent), subagent);
        if (subagentRafIdRef.current !== null || subagentFlushTimerRef.current !== null) return;

        const scheduleFlush = () => {
            subagentFlushTimerRef.current = null;
            subagentRafIdRef.current = requestAnimationFrame(() => {
                subagentRafIdRef.current = null;
                lastSubagentFlushAtRef.current = performance.now();
                const updates = pendingSubagentUpdatesRef.current;
                if (updates.size === 0) return;
                pendingSubagentUpdatesRef.current = new Map();

                startTransition(() => {
                    setSubagentMessages(prev => {
                        let next: Map<string, SubagentMessage> | null = null;
                        for (const [runKey, update] of updates) {
                            if (prev.get(runKey) === update) continue;
                            next ??= new Map(prev);
                            next.set(runKey, update);
                        }
                        return next ?? prev;
                    });
                });
            });
        };
        const sinceLastFlush = performance.now() - lastSubagentFlushAtRef.current;
        if (sinceLastFlush >= DELTA_FLUSH_MIN_INTERVAL_MS) {
            scheduleFlush();
        } else {
            subagentFlushTimerRef.current = setTimeout(scheduleFlush, DELTA_FLUSH_MIN_INTERVAL_MS - sinceLastFlush);
        }
    }, []);

    // The accumulator is the single writer of subagent React state: WS events
    // (added / delta / completed) and the asynchronous live-snapshot hydration
    // after a reload all surface through this one callback, so a transcript
    // that arrives from the server later than its deltas still reaches the card.
    useEffect(() => {
        if (!secondary) subagentAccumulator.setSnapshotLoader(id => chatApiClient.getLiveSubagentSnapshots(id));
        const unsubscribe = subagentAccumulator.addChangeListener((_taskId, subagent, subagentThreadId) => {
            if (subagentThreadId !== threadIdRef.current) return;
            // Defense against a backend that mislabels threadId: the parent
            // must be on this thread's active path (or the path is not known yet).
            if (!isInActivePath(activePathRef.current.set, subagent.parentMessageId)) return;
            queueSubagentUpdate(subagent);
        });
        return () => {
            unsubscribe();
            if (!secondary) subagentAccumulator.setSnapshotLoader(undefined);
        };
    }, [queueSubagentUpdate, secondary]);

    // Use SWR for thread data fetching (automatic deduplication, caching).
    // keepPreviousData prevents unmount/remount during thread switches by
    // keeping old data until new data arrives.
    // revalidateIfStale: false is critical for the new-chat handshake: when
    // src/pages/Main.tsx mutates this cache key with an optimistic user
    // message before navigate, a background refetch (the default) would
    // return the DB's view of the thread (without the optimistic message,
    // since auto-submit hasn't run yet) and OVERWRITE the optimistic. That
    // overwrite would erase the `optimistic-` id prefix that ChatMessageCard
    // and Chat.tsx's isNewChatArrival rely on to detect the handshake, so
    // the chat-side card would replay floatIn on top of Main.tsx's preview
    // slide-up. WebSocket events (message_added, thread_updated,
    // message_delta) keep this cache fresh in lieu of periodic revalidation.
    const { data: swrThread } = useSWR(threadId ? `thread-${threadId}` : null, () => fetchThread(threadId!), {
        revalidateOnFocus: false,
        revalidateOnReconnect: false,
        revalidateIfStale: false,
        dedupingInterval: 2000, // Dedupe requests within 2 seconds
        keepPreviousData: true,
    });

    const clearDeletionState = useCallback(() => {
        setDeletingMessageIds(() => new Set());
        deletionSnapshotsRef.current.clear();
        Object.values(deletionTimersRef.current).forEach(timer => clearTimeout(timer));
        deletionTimersRef.current = {};
    }, []);

    const applyPendingDeletions = useCallback((thread: ChatThreadWithMessages | null): ChatThreadWithMessages | null => {
        if (!thread) return thread;
        if (deletionSnapshotsRef.current.size === 0) return thread;

        const pending = Array.from(deletionSnapshotsRef.current.values()).filter(snapshot => snapshot.threadId === thread.id);
        if (pending.length === 0) return thread;

        const nextMessages = [...thread.messages];
        let mutated = false;

        pending.forEach(({ message, index }) => {
            if (nextMessages.some(m => m.id === message.id)) return;
            const insertIndex = Math.min(index, nextMessages.length);
            nextMessages.splice(insertIndex, 0, message);
            mutated = true;
        });

        return mutated ? { ...thread, messages: nextMessages } : thread;
    }, []);

    const finalizeDeletion = useCallback((messageId: string, targetThreadId?: string) => {
        deletionSnapshotsRef.current.delete(messageId);
        setDeletingMessageIds(prev => {
            if (!prev.has(messageId)) return prev;
            const next = new Set(prev);
            next.delete(messageId);
            return next;
        });
        setCurrentThread(prev => {
            if (!prev || (targetThreadId && prev.id !== targetThreadId)) return prev;
            if (!prev.messages.some(m => m.id === messageId)) return prev;
            return { ...prev, messages: prev.messages.filter(m => m.id !== messageId) };
        });
        if (deletionTimersRef.current[messageId]) {
            clearTimeout(deletionTimersRef.current[messageId]);
            delete deletionTimersRef.current[messageId];
        }
    }, []);

    const markMessageDeleting = useCallback(
        (messageId: string, targetThreadId?: string) => {
            // Intentional removal — record it so snapshots/guards never resurrect it.
            addTombstone(messageId);
            setCurrentThread(prev => {
                if (!prev || (targetThreadId && prev.id !== targetThreadId)) return prev;
                const idx = prev.messages.findIndex(m => m.id === messageId);
                if (idx !== -1 && !deletionSnapshotsRef.current.has(messageId)) {
                    deletionSnapshotsRef.current.set(messageId, { message: prev.messages[idx], index: idx, threadId: prev.id });
                }
                return prev;
            });

            setDeletingMessageIds(prev => {
                if (prev.has(messageId)) return prev;
                const next = new Set(prev);
                next.add(messageId);
                return next;
            });

            if (typeof window === 'undefined') {
                finalizeDeletion(messageId, targetThreadId);
                return;
            }

            if (deletionTimersRef.current[messageId]) {
                clearTimeout(deletionTimersRef.current[messageId]);
            }

            deletionTimersRef.current[messageId] = window.setTimeout(() => {
                finalizeDeletion(messageId, targetThreadId);
            }, MESSAGE_SMOKE_DURATION_MS);
        },
        [finalizeDeletion]
    );

    const applyThreadUpdate = useCallback(
        (mutator: (thread: ChatThreadWithMessages) => ChatThreadWithMessages) => {
            startTransition(() => {
                setCurrentThread(prevThread => {
                    if (!prevThread) return prevThread;
                    const nextThread = mutator(prevThread);
                    if (!nextThread || nextThread === prevThread) return prevThread;
                    const resolvedThread = applyPendingDeletions(nextThread);
                    currentThreadRef.current = resolvedThread;
                    return resolvedThread;
                });
            });
        },
        [applyPendingDeletions]
    );

    const mergeMessageIntoThreadCache = useCallback(
        (targetThreadId: string, newMessage: ChatMessage) => {
            void mutateThreadCache(
                `thread-${targetThreadId}`,
                (cachedThread: ChatThreadWithMessages | undefined) => {
                    if (!cachedThread || cachedThread.id !== targetThreadId) return cachedThread;
                    return applyPendingDeletions(mergeMessageIntoThread(cachedThread, newMessage)) ?? cachedThread;
                },
                { revalidate: false }
            );
        },
        [applyPendingDeletions, mutateThreadCache]
    );

    useEffect(() => {
        if (settings?.chat?.defaultModel) {
            setSelectedModel(settings.chat.defaultModel);
        }
    }, [settings?.chat?.defaultModel]);

    const loadModels = useCallback(() => {
        try {
            // Set default model if none selected and no thread-specific model
            if (models.length > 0 && !selectedModel && !currentThread?.model) {
                setSelectedModel(`${models[0].providerId}:${models[0].id}`);
            }
        } catch (error) {
            console.error('Failed to load models:', error);
        }
    }, [currentThread?.model, models, selectedModel]);

    // Reload models when providers change
    useEffect(() => {
        loadModels();
    }, [providers, loadModels]);

    useEffect(() => {
        clearDeletionState();
        clearArtifacts(); // Close artifact panel when switching threads

        // Only cleanup workspace when threadId actually changes, not on callback reference changes
        if (prevThreadIdRef.current !== threadId) {
            const previousThread = currentThreadRef.current;
            if (previousThread && previousThread.id === prevThreadIdRef.current) {
                const previousSnapshot = applyPendingDeletions(previousThread) ?? previousThread;
                void mutateThreadCache(`thread-${previousThread.id}`, previousSnapshot, { revalidate: false });
            }
            cleanupWorkspace();
            setCurrentThread(prev => (prev?.id === threadId ? prev : null));
            setActivePath([]);
            rebuildMessageIndex([]);

            // Restore streaming subagents when switching to a new thread
            if (threadId) {
                // Restore from frontend accumulator (handles normal thread switching)
                // For page refresh case, subagent messages are now persisted to database in real-time
                // and will be loaded by loadSubagentMessages effect
                const accumulatorSubagents = subagentAccumulator.getStreamingSubagentsByThread(threadId);
                if (accumulatorSubagents.length > 0) {
                    // Additional defense: verify parentMessageId exists in current thread's
                    // messages — but ONLY once messages are loaded. Filtering against a
                    // not-yet-loaded thread vanished every legitimate subagent (PM-029 #5);
                    // the gate lives in threadEventGates.ts with its regression tests.
                    const currentMessages = currentThread?.messages;
                    const loadedIds = currentMessages && currentMessages.length > 0 ? new Set(currentMessages.map(m => m.id)) : null;
                    const validSubagents = filterSubagentsByParentMessage(accumulatorSubagents, loadedIds);
                    for (const dropped of accumulatorSubagents) {
                        if (!validSubagents.includes(dropped)) {
                            console.warn('[ChatLayout] Filtering out subagent with invalid parentMessageId:', dropped.taskId, dropped.parentMessageId);
                        }
                    }

                    const restoredMap = new Map<string, SubagentMessage>();
                    for (const subagent of validSubagents) {
                        restoredMap.set(subagentRunKey(subagent), subagent);
                    }
                    setSubagentMessages(restoredMap);
                } else {
                    setSubagentMessages(new Map());
                }
                // Note: the authoritative DB refresh on thread entry lives in its own
                // effect below (keyed on threadId) so it also covers the initial mount
                // (home → thread), not just same-component param switches.
            } else {
                // No threadId, just clear
                setSubagentMessages(new Map());
            }

            prevThreadIdRef.current = threadId;
        }

        // Clear pending delta updates when thread changes
        pendingDeltaUpdatesRef.current.clear();
        if (rafIdRef.current !== null) {
            cancelAnimationFrame(rafIdRef.current);
            rafIdRef.current = null;
        }
        if (deltaFlushTimerRef.current !== null) {
            clearTimeout(deltaFlushTimerRef.current);
            deltaFlushTimerRef.current = null;
        }
        cancelPendingSubagentFlush();

        const timersRef = deletionTimersRef.current;
        const snapshotsRef = deletionSnapshotsRef.current;
        return () => {
            Object.values(timersRef).forEach(timer => clearTimeout(timer));
            snapshotsRef.clear();
            // Cleanup RAF on unmount
            if (rafIdRef.current !== null) {
                cancelAnimationFrame(rafIdRef.current);
                rafIdRef.current = null;
            }
            if (deltaFlushTimerRef.current !== null) {
                clearTimeout(deltaFlushTimerRef.current);
                deltaFlushTimerRef.current = null;
            }
            cancelPendingSubagentFlush();
        };
        // Note: currentThread?.messages is intentionally not in the dependency array
        // We only want this effect to run when threadId changes, not when messages update
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [threadId, clearDeletionState, clearArtifacts, cleanupWorkspace, applyPendingDeletions, mutateThreadCache]);

    // Force-refresh thread data from the DB whenever we ENTER a thread — both on a
    // same-component param switch (A → B) AND on a fresh mount (home → B). The
    // per-thread SWR cache uses revalidateIfStale: false to protect the new-chat
    // handshake's optimistic message, so a stale/empty snapshot left by a
    // background generation (whose websocket events this window never subscribed
    // to) would otherwise render as an empty assistant message until a manual
    // reload. The DB is authoritative after a route change; the new-chat handshake
    // is the one case we must skip so we don't clobber its optimistic UI.
    // (PM-120; background-completed threads opened from the sidebar.)
    useEffect(() => {
        if (!threadId) return;
        if (window.__pendingNewChatSubmit?.threadId === threadId) return;
        // The flag check above is dead on arrival for the new-chat handshake:
        // Chat.tsx's auto-submit effect lives in a CHILD component, and React
        // flushes child effects first — it consumes and deletes the flag before
        // this effect ever reads it. Detect the handshake the way Chat.tsx's
        // isNewChatArrival does instead: a not-yet-persisted optimistic user
        // message sitting in the cache. Refreshing in that window would
        // overwrite the cache with the DB's pre-persistence snapshot
        // (messages: [] but workspaceId already set), which made the freshly
        // animated user message vanish in the same frame the floating artifact
        // rail appeared, then re-render when message_added restored it.
        // Only the entry that OWNS the handshake may skip the refresh. On any later
        // re-entry the same cached object is just a stale snapshot, and skipping the
        // refresh there is what let the stale array survive until reload.
        const cachedThread = (cache.get(`thread-${threadId}`) as { data?: ChatThreadWithMessages } | undefined)?.data;
        if (isActiveNewChatHandshake(threadId, threadEntryFenceRef.current!.stamp, cachedThread)) return;
        let cancelled = false;
        (async () => {
            try {
                const freshThread = await fetchThread(threadId, threadEntryFenceRef.current!.stamp);
                if (!cancelled && freshThread && threadIdRef.current === threadId) {
                    mutateThreadCache(`thread-${threadId}`, freshThread, { revalidate: false });
                }
            } catch (error) {
                console.error('[ChatLayout] Failed to refresh thread on enter:', error);
            }
        })();
        return () => {
            cancelled = true;
        };
    }, [threadId, mutateThreadCache, cache]);

    // === LOADING WATCHDOG (last-resort self-healing fence) ===
    // If a thread route sits with no live state, the user is staring at an
    // endless "Loading..." — historically caused by gate misses in the entry
    // seeding flow (a stale fence rejecting every cached snapshot while
    // nothing schedules a fresh stamped fetch, e.g. after an upstream
    // remount consumed the new-chat handshake without seeding). Whatever the
    // cause, the recovery is always the same: force a fresh stamped fetch,
    // which the SWR sync effect accepts as genuine and reconciles into live
    // state. Report loudly — every trigger is a gate bug worth fixing.
    useEffect(() => {
        if (!threadId || currentThread?.id === threadId) return;
        let cancelled = false;
        let attempt = 0;
        const heal = async () => {
            if (cancelled || threadIdRef.current !== threadId || currentThreadRef.current?.id === threadId) return;
            attempt += 1;
            console.error('[ChatLayout] Thread stuck loading — watchdog forcing a stamped refetch', { threadId, attempt });
            posthog.capture(AnalyticsEvents.THREAD_LOADING_WATCHDOG_TRIGGERED, { threadId, attempt });
            try {
                const freshThread = await fetchThread(threadId);
                if (!cancelled && freshThread && threadIdRef.current === threadId) {
                    mutateThreadCache(`thread-${threadId}`, freshThread, { revalidate: false });
                }
            } catch (error) {
                console.error('[ChatLayout] Loading watchdog refetch failed:', error);
            }
        };
        // First heal after 4s (well past any normal fetch), then keep retrying
        // while still stuck (covers transient API failures too).
        const interval = setInterval(heal, 4000);
        return () => {
            cancelled = true;
            clearInterval(interval);
        };
    }, [threadId, currentThread?.id, mutateThreadCache]);

    // Fetch workspace info when thread changes
    // Prioritize artifact workspace when artifacts are enabled
    useEffect(() => {
        const fetchWorkspace = async () => {
            // Prioritize artifact workspace when artifacts are enabled
            const workspaceId =
                currentThread?.enableArtifacts && currentThread?.artifactWorkspaceId ? currentThread.artifactWorkspaceId : currentThread?.workspaceId;

            if (workspaceId) {
                try {
                    const workspace = await workspaceApiClient.getWorkspace(workspaceId);
                    // Only show name if not default workspace
                    setWorkspaceName(workspace?.name === 'Default' ? null : workspace?.name || null);
                    setWorkspacePath(workspace?.path || null);
                    setWorkspaceIsWorktree(!!workspace?.isWorktree);
                    setWorkspaceIsSession(!!workspace?.isSession);
                } catch (error) {
                    console.error('Failed to fetch workspace:', error);
                    setWorkspaceName(null);
                    setWorkspacePath(null);
                    setWorkspaceIsWorktree(false);
                    setWorkspaceIsSession(false);
                }
            } else {
                setWorkspaceName(null);
                setWorkspacePath(null);
                setWorkspaceIsWorktree(false);
                setWorkspaceIsSession(false);
            }
        };
        fetchWorkspace();
    }, [currentThread?.workspaceId, currentThread?.enableArtifacts, currentThread?.artifactWorkspaceId]);

    // Initialize workspace for thread (artifact workspace or regular workspace)
    useEffect(() => {
        if (secondary) return;
        const initWorkspaceForThread = async () => {
            // Ensure currentThread matches the URL threadId to avoid race conditions
            // during thread transitions with animation delays
            if (currentThread?.id !== threadId) {
                return;
            }

            // Determine which workspace to use:
            // - If artifact mode is enabled, use artifactWorkspaceId
            // - Otherwise, use the regular workspaceId
            const targetWorkspaceId =
                currentThread?.enableArtifacts && currentThread?.artifactWorkspaceId ? currentThread.artifactWorkspaceId : currentThread?.workspaceId;

            // No workspace to initialize
            if (!targetWorkspaceId) {
                return;
            }

            try {
                const workspace = await workspaceApiClient.getWorkspace(targetWorkspaceId);
                if (workspace) {
                    initWorkspace(
                        targetWorkspaceId,
                        workspace.path,
                        currentThread?.enableArtifacts ?? false,
                        currentThread?.metadata?.showHiddenFiles,
                        currentThread?.id
                    );
                }
            } catch (error: unknown) {
                console.error('Failed to initialize workspace:', error);
                // If workspace not found (404) and it's an artifact workspace, refresh the thread
                const errorMessage = error instanceof Error ? error.message : String(error);
                const isNotFound = errorMessage.includes('404') || errorMessage.includes('not found') || errorMessage.includes('Not found');
                if (isNotFound && currentThread?.enableArtifacts) {
                    const refreshedThread = await chatThreadManager.getThread(currentThread.id);
                    if (refreshedThread && refreshedThread.artifactWorkspaceId !== currentThread.artifactWorkspaceId) {
                        setCurrentThread(refreshedThread);
                    }
                }
            }
        };
        initWorkspaceForThread();
    }, [
        secondary,
        threadId,
        currentThread?.id,
        currentThread?.enableArtifacts,
        currentThread?.artifactWorkspaceId,
        currentThread?.workspaceId,
        currentThread?.metadata?.showHiddenFiles,
        initWorkspace,
    ]);

    // Self-healing safety net for the Artifact Sidebar binding.
    //
    // The artifact context binds to a thread's workspace via the fire-once effect above
    // plus a module-level lock state machine in ArtifactWorkspaceContext. A handful of
    // races (an init racing cleanup on a fast thread switch, a dropped concurrent init,
    // etc.) can leave the context bound to the previous thread's workspace — or to nothing
    // — and then the floating rail's click can't open the sidebar until a full page reload
    // (effectiveIsOpen requires !!workspaceId && the context thread matching the URL). This
    // is the recurring "点 float artifact rail 不展开、强刷才好" bug.
    //
    // Rather than depend on pinning the exact race, we enforce the invariant continuously:
    // once the thread has settled, if the context is NOT bound to this thread's workspace,
    // re-init. We wait one short beat so we only heal a genuinely STUCK binding (the normal
    // init above binds within that window and clears this via the deps → guard), which also
    // avoids a redundant getWorkspace on every ordinary thread switch. initWorkspace's fast
    // paths are idempotent, so a single heal converges and this cannot loop.
    useEffect(() => {
        if (secondary || !threadId || currentThread?.id !== threadId) return;
        const targetWorkspaceId =
            currentThread?.enableArtifacts && currentThread?.artifactWorkspaceId ? currentThread.artifactWorkspaceId : currentThread?.workspaceId;
        if (!targetWorkspaceId) return;
        // Already correctly bound — nothing to heal.
        if (artifactBoundWorkspaceId === targetWorkspaceId && artifactBoundThreadId === threadId) return;

        let cancelled = false;
        const timer = setTimeout(async () => {
            if (cancelled || threadIdRef.current !== threadId) return;
            try {
                const workspace = await workspaceApiClient.getWorkspace(targetWorkspaceId);
                if (cancelled || !workspace || threadIdRef.current !== threadId) return;
                console.warn('[ChatLayout] Artifact context still unbound after settle — rebinding sidebar workspace', {
                    threadId,
                    targetWorkspaceId,
                    boundWorkspaceId: artifactBoundWorkspaceId,
                    boundThreadId: artifactBoundThreadId,
                });
                initWorkspace(targetWorkspaceId, workspace.path, currentThread?.enableArtifacts ?? false, currentThread?.metadata?.showHiddenFiles, threadId);
            } catch (error) {
                console.error('[ChatLayout] Artifact context reconcile failed:', error);
            }
        }, 600);
        return () => {
            cancelled = true;
            clearTimeout(timer);
        };
    }, [
        threadId,
        currentThread?.id,
        currentThread?.enableArtifacts,
        currentThread?.artifactWorkspaceId,
        currentThread?.workspaceId,
        currentThread?.metadata?.showHiddenFiles,
        artifactBoundWorkspaceId,
        artifactBoundThreadId,
        initWorkspace,
        secondary,
    ]);

    // Sync SWR thread data to local state (for real-time updates from WebSocket)
    useEffect(() => {
        if (swrThread) {
            // useSWR keepPreviousData can briefly expose the previous thread under
            // the new route key. Applying it here makes Chat render an empty/mismatched
            // thread and delays the real switch.
            if (swrThread.id !== threadId) {
                return;
            }

            if (swrThread.isGenerating) {
                const streamingIndex = findLastMessageIndex(swrThread.messages, message => message.message.role === 'assistant');
                if (streamingIndex !== -1) {
                    deltaAccumulator.hydrateMessage(swrThread.messages[streamingIndex]);
                }
            }
            // Reconcile through the thread state ledger instead of wholesale
            // replacement. The SWR object changes identity for two very different
            // reasons and the historical vanish bugs (PM-120 family: streamed
            // messages disappearing until reload) all came from treating them
            // the same:
            //  - a GENUINE server fetch (stamped with __fetchRequestedAt by
            //    fetchThread): authoritative, applied with a recency fence so it
            //    can never delete messages streamed in after it was requested;
            //  - a CACHE patch (Main.tsx pre-warm, ThreadGenerationCacheSync
            //    isGenerating flips, switch-away writebacks): its message array
            //    is chronically stale — only thread metadata may be applied.
            const fetchStamp = (swrThread as FetchStampedThread).__fetchRequestedAt;
            const entryFence = threadEntryFenceRef.current!;
            const isGenuineFetch = isGenuineEntryFetch(swrThread.id, threadId, fetchStamp, entryFence.stamp, lastAppliedFetchStampRef.current.get(threadId!));
            const isNewChatHandshake = isActiveNewChatHandshake(threadId, entryFence.stamp, swrThread);
            setCurrentThread(prev => {
                // The single, pure precedence for how to fold this SWR object into
                // live state. Never re-derive it inline — that is the exact spot the
                // vanish/clobber P0 family kept regressing (see threadStateLedger).
                const decision = decideSnapshotApplication({ isGenuineFetch, hasLiveState: prev != null, isNewChatHandshake });
                let merged: ChatThreadWithMessages | null;
                if (decision === 'reconcile') {
                    lastAppliedFetchStampRef.current.set(threadId!, fetchStamp!);
                    merged = reconcileSnapshot(prev, swrThread, fetchStamp!).thread;
                } else if (decision === 'block') {
                    // No live state yet + not the owning handshake: keep loading. An
                    // old cache snapshot must never seed submit-capable state for a
                    // newly-entered route; the entry refresh's stamped fetch will
                    // arrive and take the reconcile branch.
                    merged = prev;
                } else {
                    merged = applyCacheMetadata(prev, swrThread);
                }
                merged = applyPendingDeletions(merged);
                setActivePath((merged?.messages ?? []).map(m => m.id));
                rebuildMessageIndex(merged?.messages ?? []);
                currentThreadRef.current = merged ?? null;
                return merged;
            });
            if (
                shouldSyncThreadModelSelection({
                    activeThreadId: threadId,
                    selectionThreadId: selectedModelThreadIdRef.current,
                    currentSelection: selectedModelRef.current,
                    incomingModel: swrThread.model,
                    isAuthoritativeSnapshot: isGenuineFetch,
                    hasUserOverride: userModelOverrideThreadIdRef.current === threadId,
                })
            ) {
                selectedModelRef.current = swrThread.model;
                selectedModelThreadIdRef.current = threadId;
                userModelOverrideThreadIdRef.current = undefined;
                setSelectedModel(swrThread.model);
            }
        } else if (swrThread === null) {
            setActivePath([]);
            rebuildMessageIndex([]);
            setCurrentThread(null);
        }
    }, [swrThread, threadId, applyPendingDeletions, setActivePath, rebuildMessageIndex]);

    useEffect(() => {
        currentThreadRef.current = currentThread ?? null;
    }, [currentThread]);

    // === VANISH GUARD (last-resort self-healing fence) ===
    // The recurring worst-case bug in this file's history is a code path that
    // replaces currentThread with a stale snapshot and silently deletes
    // messages the user just watched stream in ("gone until reload"). All known
    // paths now go through the thread state ledger, but this guard makes the
    // failure mode structurally impossible: any transition that drops a
    // recently-live message without a tombstone / slot replacement / ledger
    // drop-record is treated as a bug — the messages are restored immediately
    // and the offending transition is reported loudly.
    useEffect(() => {
        const prev = vanishGuardPrevRef.current;
        vanishGuardPrevRef.current = currentThread ?? null;
        if (!prev || !currentThread || prev.id !== currentThread.id) return;

        const lost = findIllegitimatelyLostMessages(prev, currentThread);
        if (lost.length === 0) return;

        console.error(
            `[VanishGuard] messages disappeared from thread state without a legitimate cause — restoring: ${lost
                .map(m => `${m.message.role}:${m.id}(slot=${m.metadata?.slotId ?? 'none'},vi=${m.metadata?.versionIndex ?? '-'})`)
                .join(', ')} | prev=${prev.messages.length} next=${currentThread.messages.length} (bug in whatever produced this transition)`
        );
        try {
            posthog.capture(AnalyticsEvents.THREAD_MESSAGES_VANISH_GUARD_TRIGGERED, {
                thread_id: currentThread.id,
                lost_count: lost.length,
                lost_roles: lost.map(m => m.message.role).join(','),
            });
        } catch {
            // Telemetry must never break the restore.
        }
        setCurrentThread(cur => {
            if (!cur || cur.id !== currentThread.id) return cur;
            const restored = restoreLostMessages(cur, lost);
            setActivePath(restored.messages.map(m => m.id));
            rebuildMessageIndex(restored.messages);
            currentThreadRef.current = restored;
            vanishGuardPrevRef.current = restored;
            return restored;
        });
    }, [currentThread, setActivePath, rebuildMessageIndex]);

    useEffect(() => {
        rebuildMessageIndex(currentThread?.messages ?? []);
    }, [currentThread?.messages, rebuildMessageIndex]);

    // Load persisted subagent messages when thread is loaded
    useEffect(() => {
        if (!threadId) return;

        const loadSubagentMessages = async () => {
            try {
                // The DB rows carry no liveness: a background agent that is
                // still running (run_in_background outlives the turn) has a
                // persisted row like any finished one. The server's in-flight
                // accumulators say which are still going; seeding those into
                // the renderer accumulator keeps them streaming (footer, live
                // deltas, completion) for a reload or late entry too.
                const [messages, liveSnapshots] = await Promise.all([
                    chatApiClient.getSubagentMessages(threadId),
                    chatApiClient.getLiveSubagentSnapshots(threadId).catch(error => {
                        console.warn('[ChatLayout] Live subagent snapshots unavailable:', error);
                        return [] as LiveSubagentSnapshot[];
                    }),
                ]);
                if (threadIdRef.current !== threadId) return;
                for (const snapshot of liveSnapshots) {
                    if (!snapshot.context.parentToolCallId) continue;
                    subagentAccumulator.seedLive(snapshot);
                }
                if (messages.length === 0) return;

                // Convert persisted messages to SubagentMessage format
                const subagentMap = new Map<string, SubagentMessage>();
                for (const msg of messages) {
                    const parentToolCallId = msg.parentToolCallId;
                    if (!parentToolCallId) continue;
                    // One entry per run (subagentMessageId): a resumed agent's
                    // runs share the taskId but each has its own Task card. The
                    // stored UIMessage id is empty, so the run id comes from the
                    // row id (`<threadId>--subagent-<taskId>-<ts>`).
                    const rowPrefix = `${threadId}--`;
                    const runKey = msg.message.id || (msg.id.startsWith(rowPrefix) ? msg.id.slice(rowPrefix.length) : msg.id);
                    const taskId = msg.metadata?.subagentTaskId || parseTaskIdFromSubagentMessageId(runKey) || msg.id;
                    const live = subagentAccumulator.getSubagent(runKey);

                    subagentMap.set(
                        runKey,
                        live ?? {
                            taskId,
                            message: msg.message.id ? msg.message : { ...msg.message, id: runKey },
                            isStreaming: false,
                            parentMessageId: msg.metadata?.subagentParentMessageId || '',
                            parentToolCallId,
                        }
                    );
                }

                if (subagentMap.size > 0) {
                    setSubagentMessages(prev => {
                        const merged = new Map(prev);
                        for (const [key, value] of subagentMap) {
                            // Only add if not already present (streaming takes precedence)
                            if (!merged.has(key)) {
                                merged.set(key, value);
                            }
                        }
                        return merged;
                    });
                }
            } catch (error) {
                console.error('[ChatLayout] Failed to load subagent messages:', error);
            }
        };

        loadSubagentMessages();
    }, [threadId]);

    // Track thread changes (animation disabled - handled by Chat component's threadContentReady state)
    useEffect(() => {
        prevThreadIdRef.current = threadId;
    }, [threadId]);

    useLayoutEffect(() => {
        if (!secondary || !threadId) return;
        secondaryPaneThreadIds.add(threadId);
        return () => {
            secondaryPaneThreadIds.delete(threadId);
        };
    }, [secondary, threadId]);

    // NOTE: the SWR cache's `isGenerating` flag is kept in sync app-wide (including
    // when no chat route is mounted) by <ThreadGenerationCacheSync /> in App.tsx.
    useEffect(() => {
        if (!threadId) return;

        // Whether THIS instance feeds the shared delta accumulator for a thread's events.
        const ownsFeed = (eventThreadId: string | undefined): boolean =>
            secondary ? eventThreadId === threadId : !(eventThreadId && secondaryPaneThreadIds.has(eventThreadId));

        const unsubscribeThreads = chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type === 'message_deleted') {
                const data = message.data as { id: string; threadId?: string };
                if (!data.threadId || data.threadId !== threadId) return;
                markMessageDeleting(data.id, data.threadId);
                return;
            }

            // Handle message_rollback: remove all deleted messages immediately (no animation delay)
            if (message.type === 'message_rollback') {
                const data = message.data as {
                    messageId: string;
                    threadId: string;
                    mode: 'files-only' | 'files-and-messages';
                    deletedMessageIds: string[];
                };
                if (data.threadId !== threadId) return;

                // For 'files-and-messages' mode, remove all deleted messages immediately
                if (data.mode === 'files-and-messages' && data.deletedMessageIds?.length > 0) {
                    const deletedSet = new Set(data.deletedMessageIds);
                    for (const deletedId of deletedSet) {
                        addTombstone(deletedId);
                    }
                    // Update activePathRef
                    setActivePath(activePathRef.current.list.filter(id => !deletedSet.has(id)));
                    // Remove messages from UI immediately
                    setCurrentThread(prev => {
                        if (!prev || prev.id !== data.threadId) return prev;
                        const filteredMessages = prev.messages.filter(m => !deletedSet.has(m.id));
                        if (filteredMessages.length === prev.messages.length) return prev;
                        return { ...prev, messages: filteredMessages };
                    });
                }
                return;
            }

            // Handle message_added: preserve slotId from optimistic message at same position
            if (message.type === 'message_added') {
                const newMessage = message.data as ChatMessage;

                // Always initialize delta accumulator (keeps state when user switches away and back)
                if (ownsFeed(newMessage.threadId)) deltaAccumulator.initMessage(newMessage);
                markLiveWrite(newMessage.id);

                // Only update React state for current thread
                if (newMessage.threadId !== threadId) {
                    mergeMessageIntoThreadCache(newMessage.threadId, newMessage);
                    return;
                }
                // Immediately add the new message ID to activePathRef so streaming events for it are accepted
                if (!activePathRef.current.set.has(newMessage.id)) {
                    setActivePath([...activePathRef.current.list, newMessage.id]);
                }

                // Use startTransition so replacing the optimistic message doesn't block the main thread
                startTransition(() => {
                    setCurrentThread(prevThread => {
                        if (!prevThread) {
                            return prevThread;
                        }
                        const nextThread = applyPendingDeletions(mergeMessageIntoThread(prevThread, newMessage));
                        currentThreadRef.current = nextThread;
                        return nextThread;
                    });
                });
                return;
            }

            // Handle thread_workspace_set: a workspace was auto-assigned to this thread DURING
            // generation (e.g. the temp workspace created for a fresh thread on its first turn).
            // Without handling this, currentThread keeps workspaceId=null in-session, so the
            // Artifact Sidebar's `effectiveIsOpen` (= isOpen && !stale && !!workspaceId) stays
            // false and the sidebar can't be expanded until a full page reload. Patch the cached
            // thread so the workspace context initializes immediately.
            if (message.type === 'thread_workspace_set') {
                const wsData = message.data as { id?: string; workspaceId?: string };
                if (wsData.id !== threadId || !wsData.workspaceId) return;
                setCurrentThread(prev => (prev && prev.workspaceId !== wsData.workspaceId ? { ...prev, workspaceId: wsData.workspaceId } : prev));
                return;
            }

            // A turn start carries the model it runs on (a regen on a newly picked
            // model). Keep the live thread's model in step — metadata only, the
            // message array is untouched — so the snapshot written back to the
            // cache on switch-away doesn't revert the picker to the old model.
            if (message.type === 'thread_generating') {
                const genData = message.data as { id?: string; isGenerating?: boolean; model?: string; ephemeralModel?: boolean };
                if (genData.id !== threadId || !genData.isGenerating || genData.ephemeralModel || !genData.model) return;
                const model = genData.model;
                setCurrentThread(prev => (prev && prev.id === genData.id && prev.model !== model ? { ...prev, model } : prev));
                return;
            }

            // Handle thread_updated: just refetch without slotId preservation (structural changes)
            if (message.type === 'thread_updated') {
                const threadData = message.data as ChatThread & { metadata?: { activePath?: string[] } };
                if (threadData.id !== threadId) return;

                // Immediately update activePathRef from the event data to filter streaming
                // events — but UNION it with ids currently in the live path. The event's
                // activePath is a DB snapshot from broadcast time and can predate the
                // in-flight assistant row; overwriting would make the gating guards drop
                // its streaming updates. The authoritative fetch below settles the path.
                const eventActivePath = threadData.metadata?.activePath;
                if (Array.isArray(eventActivePath)) {
                    const eventSet = new Set(eventActivePath);
                    const liveExtras = activePathRef.current.list.filter(id => !eventSet.has(id));
                    setActivePath([...eventActivePath, ...liveExtras]);
                }

                // Stamp BEFORE the fetch: the reconciler may only drop messages
                // whose last live write predates this instant (recency fence).
                const refetchRequestedAt = Date.now();
                chatThreadManager.getThread(threadId).then(thread => {
                    if (!thread || threadIdRef.current !== thread.id) return;
                    setCurrentThread(prevThread => {
                        // Ledger reconcile: keeps live slotIds and the live copy of
                        // messages streamed after the fetch started; drops messages
                        // the server authoritatively excluded (version switch).
                        const merged = applyPendingDeletions(reconcileSnapshot(prevThread, thread, refetchRequestedAt).thread);
                        setActivePath((merged?.messages ?? []).map(m => m.id));
                        rebuildMessageIndex(merged?.messages ?? []);
                        currentThreadRef.current = merged ?? null;
                        return merged;
                    });
                });
                return;
            }

            // Handle delta-based streaming updates (new efficient approach)
            if (message.type === 'message_delta') {
                const deltaPayload = message.data as MessageDeltaPayload;

                // Always apply deltas to accumulator (keeps state current when user switches away and back)
                const updatedMessage = ownsFeed(deltaPayload.threadId) ? deltaAccumulator.applyDeltas(deltaPayload) : null;
                markLiveWrite(deltaPayload.messageId);

                // Only update React state for current thread
                if (deltaPayload.threadId !== threadId) {
                    return;
                }

                // Check if the message is in the current active path
                if (!isInActivePath(activePathRef.current.set, deltaPayload.messageId)) {
                    return;
                }

                if (!updatedMessage) {
                    return;
                }

                // Batch updates using requestAnimationFrame to avoid render queue buildup
                // This is especially important for large Write tool content
                pendingDeltaUpdatesRef.current.set(deltaPayload.messageId, updatedMessage);

                if (rafIdRef.current === null && deltaFlushTimerRef.current === null) {
                    const scheduleFlush = () => {
                        deltaFlushTimerRef.current = null;
                        rafIdRef.current = requestAnimationFrame(() => {
                            rafIdRef.current = null;
                            lastDeltaFlushAtRef.current = performance.now();
                            const updates = pendingDeltaUpdatesRef.current;
                            if (updates.size === 0) return;

                            // Clear pending updates before applying
                            pendingDeltaUpdatesRef.current = new Map();

                            startTransition(() => {
                                setCurrentThread(prevThread => {
                                    if (!prevThread) return prevThread;

                                    const updatedMessages = [...prevThread.messages];
                                    let hasChanges = false;

                                    for (const [msgId, updatedMsg] of updates) {
                                        const idx = findMessageIndex(updatedMessages, msgId);
                                        if (idx !== -1) {
                                            if (updatedMessages[idx] === updatedMsg) continue;
                                            updatedMessages[idx] = updatedMsg;
                                            hasChanges = true;
                                        } else {
                                            // Message not in array yet (race condition with message_added)
                                            // Add it now to avoid losing delta updates
                                            updatedMessages.push(updatedMsg);
                                            hasChanges = true;
                                        }
                                    }

                                    if (!hasChanges) return prevThread;
                                    return applyPendingDeletions({ ...prevThread, messages: updatedMessages });
                                });
                            });
                        });
                    };
                    const sinceLastFlush = performance.now() - lastDeltaFlushAtRef.current;
                    if (sinceLastFlush >= DELTA_FLUSH_MIN_INTERVAL_MS) {
                        scheduleFlush();
                    } else {
                        deltaFlushTimerRef.current = setTimeout(scheduleFlush, DELTA_FLUSH_MIN_INTERVAL_MS - sinceLastFlush);
                    }
                }
                return;
            }

            // Handle full message sync for recovery
            if (message.type === 'message_sync') {
                const messageData = message.data as ChatMessage;

                // Always sync the accumulator (keeps state current when user switches away and back)
                if (ownsFeed(messageData.threadId)) deltaAccumulator.syncMessage(messageData);
                markLiveWrite(messageData.id);

                // Only update React state for current thread
                if (messageData.threadId !== threadId) {
                    mergeMessageIntoThreadCache(messageData.threadId, messageData);
                    return;
                }

                // Check if the message is in the current active path
                if (!isInActivePath(activePathRef.current.set, messageData.id)) {
                    return;
                }

                // Update UI with full message
                startTransition(() => {
                    setCurrentThread(prevThread => {
                        if (!prevThread) return prevThread;
                        const idx = findMessageIndex(prevThread.messages, messageData.id);
                        if (idx === -1) return prevThread;
                        const updatedMessages = [...prevThread.messages];
                        updatedMessages[idx] = messageData;
                        return applyPendingDeletions({ ...prevThread, messages: updatedMessages });
                    });
                });
                return;
            }

            // Handle legacy full message streaming (backward compatibility) and message updates
            if (message.type === 'message_streaming' || message.type === 'message_updated') {
                const messageData = message.data as ChatMessage;
                markLiveWrite(messageData.id);

                // For message_updated during active delta streaming: do NOT overwrite accumulated
                // state with a stale DB snapshot. DB writes are throttled (~1s) so the DB version
                // can be behind the delta-accumulated version. Overwriting causes text to vanish
                // and only reappear when generation completes.
                // Only merge metadata + structural changes (new parts, tool states).
                const isAccumulating = message.type === 'message_updated' && deltaAccumulator.hasMessage(messageData.id);
                const accMsgBefore = isAccumulating ? deltaAccumulator.getMessage(messageData.id) : null;
                // Captured BEFORE syncMessage merges the incoming metadata — the
                // shouldApplyStreamingMessageUpdate comparison is self-equal otherwise.
                const previousParts = accMsgBefore?.message.parts ?? [];
                const previousSnapshotId = accMsgBefore?.metadata?.snapshotId;
                const previousReactions = accMsgBefore?.metadata?.reactions;

                if (isAccumulating && ownsFeed(messageData.threadId)) {
                    // Merge metadata into accumulated message without touching text content.
                    deltaAccumulator.syncMessage(messageData);
                }

                // For message_updated during active streaming, use the accumulated message
                // (which has preserved text + merged metadata) instead of the stale DB version.
                // This is the key fix: React state must reflect the accumulated truth,
                // not the throttled DB snapshot.
                const messageForState = isAccumulating ? (deltaAccumulator.getSnapshot(messageData.id) ?? messageData) : messageData;

                if (messageData.threadId !== threadId) {
                    mergeMessageIntoThreadCache(messageData.threadId, messageForState);
                    return;
                }

                // Check if the message is in the current active path
                // This prevents streaming updates from affecting the UI after version switch
                // The streaming continues in the background and updates the database,
                // but we only update the UI if the message is in the currently displayed path
                if (!isInActivePath(activePathRef.current.set, messageData.id)) {
                    return;
                }

                // For message_updated after delta streaming, only apply when it carries
                // something the deltas don't (important metadata, a new part such as a
                // permission tool part, or a tool state transition). The pure predicate
                // lives in threadEventGates.ts with its regression tests (PM-034 #1:
                // skipping a parts-growth update left permission cards detached).
                if (
                    isAccumulating &&
                    !shouldApplyStreamingMessageUpdate({
                        metadata: messageData.metadata as Parameters<typeof shouldApplyStreamingMessageUpdate>[0]['metadata'],
                        updatedParts: messageData.message.parts ?? [],
                        previousParts,
                        previousSnapshotId,
                        previousReactions,
                    })
                ) {
                    return;
                }

                // Use startTransition to mark streaming updates as low priority
                // This allows the UI to remain responsive during rapid updates
                // (especially important for large Write tool content)
                startTransition(() => {
                    setCurrentThread(prevThread => {
                        if (!prevThread) return prevThread;
                        const idx = findMessageIndex(prevThread.messages, messageForState.id);
                        if (idx === -1) return prevThread;
                        const updatedMessages = [...prevThread.messages];
                        updatedMessages[idx] = messageForState;
                        return applyPendingDeletions({ ...prevThread, messages: updatedMessages });
                    });
                });
                return;
            }

            if (message.type === 'generation_completed') {
                const completedData = message.data as { threadId?: string };
                if (completedData.threadId === threadId) {
                    pendingDeltaUpdatesRef.current.clear();
                    if (rafIdRef.current !== null) {
                        cancelAnimationFrame(rafIdRef.current);
                        rafIdRef.current = null;
                    }
                    if (deltaFlushTimerRef.current !== null) {
                        clearTimeout(deltaFlushTimerRef.current);
                        deltaFlushTimerRef.current = null;
                    }
                }
                if (completedData.threadId && ownsFeed(completedData.threadId)) {
                    deltaAccumulator.cleanupThread(completedData.threadId);
                    subagentAccumulator.cleanupByThread(completedData.threadId);
                }
                return;
            }

            // Live inner tool calls from a run_script sandbox — accumulate so the
            // run_script card can show them as they happen (independent of thread switch).
            if (message.type === 'ptc_inner_call') {
                if (secondary) return;
                const payload = message.data as { parentToolCallId?: string; call?: PtcInnerCall };
                if (payload?.parentToolCallId && payload.call) {
                    ptcLiveCalls.push(payload.parentToolCallId, payload.call);
                }
                return;
            }

            // Handle subagent streaming events. The accumulator is always fed
            // regardless of the current thread (state survives switching away and
            // back); React state is updated through its change listeners, which
            // apply each pane's current-thread / active-path guards and coalesce.
            // The routed pane is the one feeder; a split pane only listens.
            if (secondary) return;
            if (message.type === 'subagent_message_added') {
                subagentAccumulator.initMessage(message.data as SubagentMessageAddedPayload);
                return;
            }

            if (message.type === 'subagent_message_delta') {
                subagentAccumulator.applyDeltas(message.data as SubagentStreamPayload);
                return;
            }

            if (message.type === 'subagent_message_completed') {
                // Passing finalMessage (the storage-truncated version since
                // 0.0.969) swaps out the fat live transcript: during a
                // multi-hour sprint every finished subagent otherwise keeps its
                // FULL streamed message in renderer memory until the whole turn
                // ends — the retention the renderer allocation profile named
                // (processThreadSyncRawMessage stacks).
                const payload = message.data as SubagentStreamPayload;
                subagentAccumulator.completeSubagent(payload.context, payload.finalMessage);
                return;
            }
        });

        return () => {
            unsubscribeThreads();
        };
    }, [
        threadId,
        secondary,
        applyPendingDeletions,
        markMessageDeleting,
        setActivePath,
        findMessageIndex,
        mergeMessageIntoThreadCache,
        mutateThreadCache,
        rebuildMessageIndex,
    ]);

    const handleModelChange = useCallback(
        (modelId: string) => {
            if (modelId) {
                selectedModelRef.current = modelId;
                selectedModelThreadIdRef.current = threadId;
                userModelOverrideThreadIdRef.current = threadId;
                setSelectedModel(modelId);
                // Record model usage when user selects it
                recordModelUsage(modelId);
            }
        },
        [recordModelUsage, threadId]
    );

    const handleSetIsLoading = useCallback((loading: boolean) => {
        setIsLoading(loading);
    }, []);

    const handleShowShadowChange = useCallback((showShadow: boolean) => {
        setShowBottomShadow(showShadow);
    }, []);

    const chatThreadInfo = useMemo(
        () =>
            currentThread
                ? {
                      threadId: currentThread.id,
                      title: currentThread.title,
                      messageCount: currentThread.messages.length,
                      selectedModel,
                      models,
                      isLoading,
                      isIncognito: currentThread.isIncognito,
                      workspaceName,
                      workspacePath,
                      workspaceIsWorktree,
                      workspaceIsSession,
                      onModelChange: handleModelChange,
                      onRefreshModels: loadModels,
                  }
                : undefined,
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [
            currentThread?.id,
            currentThread?.title,
            currentThread?.messages.length,
            currentThread?.isIncognito,
            selectedModel,
            models,
            isLoading,
            workspaceName,
            workspacePath,
            workspaceIsWorktree,
            workspaceIsSession,
            handleModelChange,
            loadModels,
        ]
    );

    const rightPanelContent = useMemo(
        () => (
            <>
                <ArtifactPanel />
                <ArtifactSidebar />
            </>
        ),
        []
    );

    // Chat's per-flush props go through ChatSlotContext instead of a
    // cloneElement here, so the element handed to <Layout> is the SAME object
    // every render and memo(Layout) can bail out — the title bar / chrome no
    // longer re-renders 25×/s while a message streams. Only ChatSlot (and thus
    // Chat) consumes the context.
    const chatSlot = useMemo<ChatSlotValue>(
        () => ({
            children,
            props: {
                currentThread,
                models,
                selectedModel,
                setSelectedModel: handleModelChange,
                isLoading,
                setIsLoading: handleSetIsLoading,
                loadModels,
                onShowShadowChange: handleShowShadowChange,
                updateThread: applyThreadUpdate,
                deletingMessageIds,
                subagentMessages,
            },
        }),
        [
            children,
            currentThread,
            models,
            selectedModel,
            handleModelChange,
            isLoading,
            handleSetIsLoading,
            loadModels,
            handleShowShadowChange,
            applyThreadUpdate,
            deletingMessageIds,
            subagentMessages,
        ]
    );

    if (secondary) {
        return <ChatSlotContext.Provider value={chatSlot}>{CHAT_SLOT_ELEMENT}</ChatSlotContext.Provider>;
    }

    return (
        <>
            {currentThread && <ThreadResourcesButton messages={currentThread.messages} workspacePath={workspacePath} />}
            <ChatSlotContext.Provider value={chatSlot}>
                <Layout chatThreadInfo={chatThreadInfo} showBottomShadow={showBottomShadow} rightPanel={rightPanelContent}>
                    {CHAT_SPLIT_HOST_ELEMENT}
                </Layout>
            </ChatSlotContext.Provider>
        </>
    );
}

interface ChatSlotValue {
    children: React.ReactNode;
    props: Record<string, unknown>;
}

const ChatSlotContext = createContext<ChatSlotValue | null>(null);

function ChatSlot() {
    const slot = useContext(ChatSlotContext);
    if (!slot) return null;
    return React.isValidElement(slot.children) ? React.cloneElement(slot.children, slot.props) : slot.children;
}

/**
 * The routed pane plus, when a thread has been dropped beside it, a split pane
 * running the same `children` (the route's <Chat />) under its own ChatLayout.
 */
function ChatSplitSlot() {
    const slot = useContext(ChatSlotContext);
    const children = slot?.children;
    // Stable per route element, so the split pane's subtree bails out of the
    // routed pane's per-delta context updates.
    const secondaryTree = useMemo(() => <ChatLayout>{children}</ChatLayout>, [children]);
    return <ChatSplitHost secondary={secondaryTree}>{CHAT_SLOT_ELEMENT}</ChatSplitHost>;
}

// One element for the lifetime of the module: identical `children` on every
// ChatLayout render is what lets memo(Layout) skip re-rendering.
const CHAT_SLOT_ELEMENT = (
    <div className="h-full">
        <ChatSlot />
    </div>
);
const CHAT_SPLIT_HOST_ELEMENT = (
    <div className="h-full">
        <ChatSplitSlot />
    </div>
);
