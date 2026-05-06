import React, { useState, useEffect, useCallback, useRef, useMemo, startTransition } from 'react';
import { useParams } from 'react-router-dom';
import useSWR, { mutate, useSWRConfig } from 'swr';
import { Layout } from '@/components/Layout';
import { newChatThreadManager as chatThreadManager, ChatThreadWithMessages, ChatThread, ChatMessage } from '@/lib/newChatThreads';
import { BroadcastMessage, workspaceApiClient, chatApiClient } from '@/services';
import { deltaAccumulator } from '@/lib/deltaAccumulator';
import { subagentAccumulator } from '@/lib/subagentAccumulator';
import { parseTaskIdFromSubagentMessageId } from '@/lib/subagentMessageUtils';
import type { MessageDeltaPayload, SubagentMessage, SubagentMessageAddedPayload, SubagentStreamPayload } from '@/types/streaming';
import { useProvidersWithSync } from '@/hooks/useProvidersWithSync';
import { useModelsWithSync, useModelUsage, useSettings } from '@/hooks';
import { MESSAGE_SMOKE_DURATION_MS } from '@/constants/animations';
import { ArtifactPanel } from '@/components/artifacts';
import { ArtifactSidebar } from '@/components/artifacts/ArtifactSidebar';
import { useArtifactPanelContext } from '@/contexts/useArtifactPanelContext';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';

// SWR fetcher for thread data
const fetchThread = async (id: string): Promise<ChatThreadWithMessages | null> => {
    if (!id) return null;
    const thread = await chatThreadManager.getThread(id);
    return thread ?? null;
};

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
    const { threadId } = useParams<{ threadId: string }>();
    const { settings } = useSettings();
    const { providers } = useProvidersWithSync();
    const { recordModelUsage } = useModelUsage();
    const { clearArtifacts } = useArtifactPanelContext();
    const { initWorkspace, cleanup: cleanupWorkspace } = useArtifactWorkspaceContext();
    const { cache } = useSWRConfig();
    // Initialize currentThread from the SWR cache when available so the very
    // first render after navigation (e.g. from new-chat in src/pages/Main.tsx,
    // which pre-warms the cache before navigate) already has thread data and
    // Chat.tsx skips its "Loading..." screen — eliminating the post-animation
    // flash.
    const [currentThread, setCurrentThread] = useState<ChatThreadWithMessages | null>(() => {
        if (!threadId) return null;
        const entry = cache.get(`thread-${threadId}`);
        const cached = (entry as { data?: ChatThreadWithMessages } | undefined)?.data;
        return cached && cached.id === threadId ? cached : null;
    });
    const { models } = useModelsWithSync();
    const [selectedModel, setSelectedModel] = useState<string>();
    const [isLoading, setIsLoading] = useState(false);
    const [showBottomShadow, setShowBottomShadow] = useState(false);
    const [deletingMessageIds, setDeletingMessageIds] = useState<Set<string>>(new Set());
    const deletionSnapshotsRef = useRef<Map<string, { message: ChatMessage; index: number; threadId: string }>>(new Map());
    const deletionTimersRef = useRef<Record<string, number>>({});
    const [workspaceName, setWorkspaceName] = useState<string | null>(null);
    const [workspacePath, setWorkspacePath] = useState<string | null>(null);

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

    // Use SWR for thread data fetching (automatic deduplication, caching).
    // keepPreviousData prevents unmount/remount during thread switches by
    // keeping old data until new data arrives.
    // revalidateIfStale: false is critical for the new-chat handshake: when
    // src/pages/Main.tsx mutates this cache key with an optimistic user
    // message before navigate, a background refetch (the default) would
    // return the DB's view of the thread (without the optimistic message,
    // since auto-submit hasn't run yet) and OVERWRITE the optimistic. The
    // overwrite then leaves Chat's auto-submit's sendMessage to add its own
    // optimistic with a slotId NOT in window.__skipUserMessageEntryForSlots,
    // which re-triggers the floatIn + sheen animations on top of Main.tsx's
    // already-played preview animations. WebSocket events (message_added,
    // thread_updated, message_delta) keep this cache fresh in lieu of
    // periodic revalidation.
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
            const _t0 = performance.now();
            startTransition(() => {
                setCurrentThread(prevThread => {
                    if (!prevThread) return prevThread;
                    const nextThread = mutator(prevThread);
                    if (!nextThread || nextThread === prevThread) return prevThread;
                    console.log(`[PERF] applyThreadUpdate: mutator ran in ${(performance.now() - _t0).toFixed(1)}ms`);
                    return applyPendingDeletions(nextThread);
                });
            });
        },
        [applyPendingDeletions]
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
            console.log('[ChatLayout] Thread changed from', prevThreadIdRef.current, 'to', threadId, '- cleaning up workspace');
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
                    // Additional defense: verify parentMessageId exists in current thread's messages
                    // This prevents showing subagents that don't belong to this thread even if
                    // the backend sent incorrect threadId
                    // Note: Only filter if messages are loaded; if not loaded yet, show all subagents
                    // (they will be validated again when messages load)
                    const currentMessages = currentThread?.messages;
                    let validSubagents = accumulatorSubagents;

                    if (currentMessages && currentMessages.length > 0) {
                        const currentMessageIds = new Set(currentMessages.map(m => m.id));
                        validSubagents = accumulatorSubagents.filter(s => {
                            const isValid = currentMessageIds.has(s.parentMessageId);
                            if (!isValid) {
                                console.warn('[ChatLayout] Filtering out subagent with invalid parentMessageId:', s.taskId, s.parentMessageId);
                            }
                            return isValid;
                        });
                        console.log(
                            '[ChatLayout] Restoring',
                            validSubagents.length,
                            'of',
                            accumulatorSubagents.length,
                            'streaming subagents from accumulator (filtered)'
                        );
                    } else {
                        console.log(
                            '[ChatLayout] Restoring',
                            accumulatorSubagents.length,
                            'streaming subagents from accumulator (messages not loaded yet, skipping filter)'
                        );
                    }

                    const restoredMap = new Map<string, SubagentMessage>();
                    for (const subagent of validSubagents) {
                        restoredMap.set(subagent.taskId, subagent);
                    }
                    setSubagentMessages(restoredMap);
                } else {
                    setSubagentMessages(new Map());
                }

                // Force-refresh thread data on every thread switch.
                // Why: WebSocket handlers (message_added, message_delta, thread_updated) update
                // currentThread React state but NEVER mutate the SWR cache. Combined with
                // revalidateIfStale: false, SWR returns whatever cached snapshot it has — which
                // may be stale or even empty (e.g., from a prior session, or from a window
                // when the listener was filtering events by threadId). Without this refresh,
                // switching mid-generation from A to B can render B with missing messages.
                //
                // The new-chat handshake's reliance on revalidateIfStale: false is preserved:
                // this whole block only runs when prevThreadIdRef.current !== threadId, which
                // is false on initial mount (the ref is initialized to threadId at line 71).
                const isNewChatHandshake = window.__pendingNewChatSubmit?.threadId === threadId;
                if (!isNewChatHandshake) {
                    (async () => {
                        try {
                            const freshThread = await fetchThread(threadId);
                            if (freshThread && threadIdRef.current === threadId) {
                                mutate(`thread-${threadId}`, freshThread, { revalidate: false });
                            }
                        } catch (error) {
                            console.error('[ChatLayout] Failed to refresh thread on switch:', error);
                        }
                    })();
                }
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
        };
        // Note: currentThread?.messages is intentionally not in the dependency array
        // We only want this effect to run when threadId changes, not when messages update
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [threadId, clearDeletionState, clearArtifacts, cleanupWorkspace]);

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
                } catch (error) {
                    console.error('Failed to fetch workspace:', error);
                    setWorkspaceName(null);
                    setWorkspacePath(null);
                }
            } else {
                setWorkspaceName(null);
                setWorkspacePath(null);
            }
        };
        fetchWorkspace();
    }, [currentThread?.workspaceId, currentThread?.enableArtifacts, currentThread?.artifactWorkspaceId]);

    // Initialize workspace for thread (artifact workspace or regular workspace)
    useEffect(() => {
        const initWorkspaceForThread = async () => {
            // Ensure currentThread matches the URL threadId to avoid race conditions
            // during thread transitions with animation delays
            if (currentThread?.id !== threadId) {
                console.log('[ChatLayout] Skipping workspace init - thread ID mismatch:', {
                    currentThreadId: currentThread?.id,
                    urlThreadId: threadId,
                });
                return;
            }

            // Determine which workspace to use:
            // - If artifact mode is enabled, use artifactWorkspaceId
            // - Otherwise, use the regular workspaceId
            const targetWorkspaceId =
                currentThread?.enableArtifacts && currentThread?.artifactWorkspaceId ? currentThread.artifactWorkspaceId : currentThread?.workspaceId;

            console.log('[ChatLayout] Checking workspace:', {
                enableArtifacts: currentThread?.enableArtifacts,
                artifactWorkspaceId: currentThread?.artifactWorkspaceId,
                workspaceId: currentThread?.workspaceId,
                targetWorkspaceId,
            });

            // No workspace to initialize
            if (!targetWorkspaceId) {
                console.log('[ChatLayout] No workspace to initialize');
                return;
            }

            try {
                console.log('[ChatLayout] Fetching workspace:', targetWorkspaceId);
                const workspace = await workspaceApiClient.getWorkspace(targetWorkspaceId);
                console.log('[ChatLayout] Workspace fetched:', workspace);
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
                    console.log('[ChatLayout] Artifact workspace not found, refreshing thread to get new workspace ID');
                    const refreshedThread = await chatThreadManager.getThread(currentThread.id);
                    if (refreshedThread && refreshedThread.artifactWorkspaceId !== currentThread.artifactWorkspaceId) {
                        console.log('[ChatLayout] Got new workspace ID:', refreshedThread.artifactWorkspaceId);
                        setCurrentThread(refreshedThread);
                    }
                }
            }
        };
        initWorkspaceForThread();
    }, [
        threadId,
        currentThread?.id,
        currentThread?.enableArtifacts,
        currentThread?.artifactWorkspaceId,
        currentThread?.workspaceId,
        currentThread?.metadata?.showHiddenFiles,
        initWorkspace,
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
            setActivePath(swrThread.messages.map(m => m.id));
            const nextThread = applyPendingDeletions(swrThread);
            rebuildMessageIndex(nextThread?.messages ?? []);
            setCurrentThread(nextThread);
            if (swrThread.model) {
                setSelectedModel(swrThread.model);
            }
        } else if (swrThread === null) {
            setActivePath([]);
            rebuildMessageIndex([]);
            setCurrentThread(null);
        }
    }, [swrThread, threadId, applyPendingDeletions, setActivePath, rebuildMessageIndex]);

    useEffect(() => {
        rebuildMessageIndex(currentThread?.messages ?? []);
    }, [currentThread?.messages, rebuildMessageIndex]);

    // Load persisted subagent messages when thread is loaded
    useEffect(() => {
        if (!threadId) return;

        const loadSubagentMessages = async () => {
            try {
                const messages = await chatApiClient.getSubagentMessages(threadId);
                if (messages.length === 0) return;

                // Convert persisted messages to SubagentMessage format
                const subagentMap = new Map<string, SubagentMessage>();
                for (const msg of messages) {
                    const parentToolCallId = msg.parentToolCallId;
                    if (!parentToolCallId) continue;
                    const taskId = msg.metadata?.subagentTaskId || parseTaskIdFromSubagentMessageId(msg.message.id) || msg.id;

                    subagentMap.set(taskId, {
                        taskId,
                        message: msg.message,
                        isStreaming: false,
                        parentMessageId: msg.metadata?.subagentParentMessageId || '',
                        parentToolCallId,
                    });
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

    useEffect(() => {
        if (!threadId) return;

        const unsubscribeThreads = chatThreadManager.addListener((message: BroadcastMessage) => {
            // Keep the SWR cache's `isGenerating` flag in sync for OFF-SCREEN threads only.
            // Why off-screen only: WebSocket message events (message_added, message_delta,
            // message_updated) update React state's `currentThread` but never mutate the SWR
            // cache, so the cache's `messages` for the currently-viewed thread is the stale
            // fetch-time snapshot. If we mutated the cache here for the current thread, the
            // `swrThread` → `setCurrentThread` sync above would overwrite React state's
            // freshly-streamed messages with that stale snapshot — making the just-rendered
            // assistant reply visibly disappear at the end of generation. (Chat.tsx already
            // updates `localIsLoading` for the current thread via its own `thread_generating`
            // handler, so we don't need the cache mutation for it.)
            // For off-screen threads, this still prevents the b6781f90 bug: switching back
            // to a thread that finished off-screen serves a cached snapshot with the correct
            // `isGenerating=false`, so the typewriter animation doesn't replay from empty.
            if (message.type === 'thread_generating') {
                const threadData = message.data as { id: string; isGenerating: boolean; model?: string };
                if (threadData?.id && threadData.id !== threadId) {
                    mutate(
                        `thread-${threadData.id}`,
                        (current: ChatThreadWithMessages | undefined) => {
                            if (!current) return current;
                            if (current.isGenerating === threadData.isGenerating) return current;
                            return { ...current, isGenerating: threadData.isGenerating };
                        },
                        { revalidate: false }
                    );
                }
                // Fall through — don't return, so other downstream handlers (none today,
                // but future-proof) still see the event.
            }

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
                console.log(`[PERF] message_added received at ${performance.now().toFixed(1)}ms`);
                const newMessage = message.data as ChatMessage;

                // Always initialize delta accumulator (keeps state when user switches away and back)
                deltaAccumulator.initMessage(newMessage);

                // Only update React state for current thread
                if (newMessage.threadId !== threadId) {
                    return;
                }

                // Immediately add the new message ID to activePathRef so streaming events for it are accepted
                if (!activePathRef.current.set.has(newMessage.id)) {
                    setActivePath([...activePathRef.current.list, newMessage.id]);
                }

                // Use startTransition so replacing the optimistic message doesn't block the main thread
                startTransition(() => {
                    setCurrentThread(prevThread => {
                        if (!prevThread) return prevThread;

                        // Check if message already exists (avoid duplicates)
                        if (prevThread.messages.some(m => m.id === newMessage.id)) {
                            return prevThread;
                        }

                        const newDepth = newMessage.metadata?.depth;

                        // Find optimistic message at the same depth to replace
                        // Optimistic messages have IDs starting with "optimistic-"
                        let optimisticIndex = prevThread.messages.findIndex(m => m.id.startsWith('optimistic-') && m.metadata?.depth === newDepth);

                        // Fallback: if depth doesn't match (can happen due to activePath vs messages.length mismatch),
                        // find the last optimistic message with the same role
                        if (optimisticIndex === -1) {
                            optimisticIndex = findLastMessageIndex(
                                prevThread.messages,
                                message => message.id.startsWith('optimistic-') && message.message.role === newMessage.message.role
                            );
                        }

                        let messageWithSlotId = newMessage;

                        if (optimisticIndex !== -1) {
                            // Preserve the slotId from the optimistic message for smooth UI transition
                            const optimisticSlotId = prevThread.messages[optimisticIndex].metadata?.slotId;
                            if (optimisticSlotId && optimisticSlotId !== newMessage.metadata?.slotId) {
                                messageWithSlotId = {
                                    ...newMessage,
                                    metadata: {
                                        ...newMessage.metadata,
                                        slotId: optimisticSlotId,
                                    },
                                };
                            }

                            // Replace the optimistic message with the real message
                            const updatedMessages = [...prevThread.messages];
                            updatedMessages[optimisticIndex] = messageWithSlotId;
                            return applyPendingDeletions({
                                ...prevThread,
                                messages: updatedMessages,
                            });
                        }

                        // Check if there's an existing message with the same slotId to replace (retry scenario)
                        const newSlotId = newMessage.metadata?.slotId;
                        if (newSlotId) {
                            const existingSlotIndex = prevThread.messages.findIndex(m => m.metadata?.slotId === newSlotId && m.id !== newMessage.id);
                            if (existingSlotIndex !== -1) {
                                // Replace the existing message with the new one (retry/regenerate)
                                // Also truncate messages after the replaced message (they are no longer in the active path)
                                const updatedMessages = prevThread.messages.slice(0, existingSlotIndex);
                                updatedMessages.push(messageWithSlotId);
                                return applyPendingDeletions({
                                    ...prevThread,
                                    messages: updatedMessages,
                                });
                            }
                        }

                        // No optimistic message or existing slot found, just append
                        return applyPendingDeletions({
                            ...prevThread,
                            messages: [...prevThread.messages, messageWithSlotId],
                        });
                    });
                });
                return;
            }

            // Handle thread_updated: just refetch without slotId preservation (structural changes)
            if (message.type === 'thread_updated') {
                const threadData = message.data as ChatThread & { metadata?: { activePath?: string[] } };
                if (threadData.id !== threadId) return;

                // Immediately update activePathRef from the event data to filter streaming events
                // This happens synchronously before the async getThread call
                const eventActivePath = threadData.metadata?.activePath;
                if (Array.isArray(eventActivePath)) {
                    setActivePath(eventActivePath);
                }

                chatThreadManager.getThread(threadId).then(thread => {
                    if (!thread || threadIdRef.current !== thread.id) return;
                    // Update activePathRef with the fetched thread's message IDs
                    setActivePath(thread.messages.map(m => m.id));
                    setCurrentThread(prevThread => {
                        if (!prevThread) return applyPendingDeletions(thread);
                        // Build id -> slotId map for existing messages
                        const prevSlotIdsById = new Map<string, string>();
                        for (const msg of prevThread.messages) {
                            if (msg.metadata?.slotId) {
                                prevSlotIdsById.set(msg.id, msg.metadata.slotId);
                            }
                        }
                        // Preserve slotIds for messages that still exist
                        const messagesWithPreservedSlotIds = thread.messages.map(msg => {
                            const prevSlotId = prevSlotIdsById.get(msg.id);
                            if (prevSlotId && prevSlotId !== msg.metadata?.slotId) {
                                return {
                                    ...msg,
                                    metadata: {
                                        ...msg.metadata,
                                        slotId: prevSlotId,
                                    },
                                };
                            }
                            return msg;
                        });
                        return applyPendingDeletions({
                            ...thread,
                            messages: messagesWithPreservedSlotIds,
                        });
                    });
                });
                return;
            }

            // Handle delta-based streaming updates (new efficient approach)
            if (message.type === 'message_delta') {
                const deltaPayload = message.data as MessageDeltaPayload;

                // Always apply deltas to accumulator (keeps state current when user switches away and back)
                const updatedMessage = deltaAccumulator.applyDeltas(deltaPayload);

                // Only update React state for current thread
                if (deltaPayload.threadId !== threadId) {
                    return;
                }

                // Check if the message is in the current active path
                if (activePathRef.current.set.size > 0 && !activePathRef.current.set.has(deltaPayload.messageId)) {
                    return;
                }

                if (!updatedMessage) {
                    return;
                }

                // Batch updates using requestAnimationFrame to avoid render queue buildup
                // This is especially important for large Write tool content
                pendingDeltaUpdatesRef.current.set(deltaPayload.messageId, updatedMessage);

                if (rafIdRef.current === null) {
                    rafIdRef.current = requestAnimationFrame(() => {
                        rafIdRef.current = null;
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
                }
                return;
            }

            // Handle full message sync for recovery
            if (message.type === 'message_sync') {
                const messageData = message.data as ChatMessage;

                // Always sync the accumulator (keeps state current when user switches away and back)
                deltaAccumulator.syncMessage(messageData);

                // Only update React state for current thread
                if (messageData.threadId !== threadId) return;

                // Check if the message is in the current active path
                if (activePathRef.current.set.size > 0 && !activePathRef.current.set.has(messageData.id)) {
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

                // For message_updated during active delta streaming: do NOT overwrite accumulated
                // state with a stale DB snapshot. DB writes are throttled (~1s) so the DB version
                // can be behind the delta-accumulated version. Overwriting causes text to vanish
                // and only reappear when generation completes.
                // Only merge metadata + structural changes (new parts, tool states).
                const isAccumulating = message.type === 'message_updated' && deltaAccumulator.hasMessage(messageData.id);
                const accMsgBefore = isAccumulating ? deltaAccumulator.getMessage(messageData.id) : null;
                const previousParts = accMsgBefore?.message.parts ?? [];
                const previousSnapshotId = accMsgBefore?.metadata?.snapshotId;
                const previousToolStates = new Map<string, string>();
                for (const part of previousParts) {
                    const toolCallId = (part as { toolCallId?: string }).toolCallId;
                    if (toolCallId) {
                        previousToolStates.set(toolCallId, (part as { state?: string }).state ?? '');
                    }
                }

                if (isAccumulating) {
                    // Merge metadata into accumulated message without touching text content.
                    deltaAccumulator.syncMessage(messageData);
                }

                // Only update React state for current thread
                if (messageData.threadId !== threadId) return;

                // Check if the message is in the current active path
                // This prevents streaming updates from affecting the UI after version switch
                // The streaming continues in the background and updates the database,
                // but we only update the UI if the message is in the currently displayed path
                if (activePathRef.current.set.size > 0 && !activePathRef.current.set.has(messageData.id)) {
                    return;
                }

                // For message_updated during active streaming, use the accumulated message
                // (which has preserved text + merged metadata) instead of the stale DB version.
                // This is the key fix: React state must reflect the accumulated truth,
                // not the throttled DB snapshot.
                const messageForState = isAccumulating ? (deltaAccumulator.getSnapshot(messageData.id) ?? messageData) : messageData;

                // For message_updated after delta streaming, check if there are important updates
                // that need immediate UI refresh (metadata changes or new parts like tool parts)
                if (isAccumulating) {
                    const metadata = messageData.metadata as (typeof messageData.metadata & { _stuckStateFixed?: unknown }) | undefined;
                    // Check for meaningful metadata changes
                    const hasImportantMetadata = Boolean(
                        metadata?.usage ||
                            metadata?.turnEndReason ||
                            metadata?._stuckStateFixed ||
                            (metadata?.snapshotId !== undefined && metadata.snapshotId !== previousSnapshotId) ||
                            metadata?.usedMemories?.length ||
                            metadata?.autoSelectedTools?.length ||
                            metadata?.autoSelectedSkills?.length ||
                            metadata?.createdMemories?.length ||
                            metadata?.deletedMemories?.length
                    );
                    const updatedParts = messageData.message.parts ?? [];
                    const hasPartCountChange = updatedParts.length !== previousParts.length;
                    const hasToolStateChange = updatedParts.some(part => {
                        const toolCallId = (part as { toolCallId?: string }).toolCallId;
                        if (!toolCallId) return false;
                        const previousState = previousToolStates.get(toolCallId);
                        return previousState !== undefined && previousState !== ((part as { state?: string }).state ?? '');
                    });
                    // Skip update only if there are truly no meaningful changes.
                    if (!hasImportantMetadata && !hasPartCountChange && !hasToolStateChange) {
                        return;
                    }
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
                }
                if (completedData.threadId) {
                    deltaAccumulator.cleanupThread(completedData.threadId);
                }
                return;
            }

            // Handle subagent streaming events
            // Always update accumulator regardless of current thread (to preserve state when switching back)
            // Only update React state if the event is for the current thread
            if (message.type === 'subagent_message_added') {
                const payload = message.data as SubagentMessageAddedPayload;

                // Always initialize accumulator (keeps state when user switches away and back)
                subagentAccumulator.initMessage(payload);

                // Only update React state for current thread
                if (payload.context.threadId !== threadId) return;

                // Additional defense: verify parentMessageId exists in current thread
                // This prevents showing subagents that don't belong to this thread even if
                // the backend sent incorrect threadId
                if (activePathRef.current.set.size > 0 && !activePathRef.current.set.has(payload.context.parentMessageId)) {
                    console.warn(
                        '[ChatLayout] Ignoring subagent_message_added with invalid parentMessageId:',
                        payload.context.taskId,
                        payload.context.parentMessageId
                    );
                    return;
                }

                // Update state immediately (no startTransition - we want real-time updates)
                setSubagentMessages(prev => {
                    const updated = new Map(prev);
                    updated.set(payload.context.taskId, {
                        taskId: payload.context.taskId,
                        message: payload.message,
                        isStreaming: true,
                        parentMessageId: payload.context.parentMessageId,
                        parentToolCallId: payload.context.parentToolCallId,
                    });
                    return updated;
                });
                return;
            }

            if (message.type === 'subagent_message_delta') {
                const payload = message.data as SubagentStreamPayload;

                // Always apply deltas to accumulator (keeps state current when user switches away and back)
                subagentAccumulator.applyDeltas(payload);

                // Only update React state for current thread
                if (payload.context.threadId !== threadId) return;

                // Additional defense: verify parentMessageId exists in current thread
                if (activePathRef.current.set.size > 0 && !activePathRef.current.set.has(payload.context.parentMessageId)) {
                    return;
                }

                // Get updated message from accumulator and update state immediately
                const updatedSubagent = subagentAccumulator.getSubagent(payload.context.taskId);
                if (updatedSubagent) {
                    setSubagentMessages(prev => {
                        const updated = new Map(prev);
                        updated.set(payload.context.taskId, updatedSubagent);
                        return updated;
                    });
                }
                return;
            }

            if (message.type === 'subagent_message_completed') {
                const payload = message.data as SubagentStreamPayload;

                // Always mark as completed in accumulator
                subagentAccumulator.completeSubagent(payload.context);

                // Only update React state for current thread
                if (payload.context.threadId !== threadId) return;

                // Additional defense: verify parentMessageId exists in current thread
                if (activePathRef.current.set.size > 0 && !activePathRef.current.set.has(payload.context.parentMessageId)) {
                    return;
                }

                // Update state immediately
                const completedSubagent = subagentAccumulator.getSubagent(payload.context.taskId);
                if (completedSubagent) {
                    setSubagentMessages(prev => {
                        const updated = new Map(prev);
                        updated.set(payload.context.taskId, completedSubagent);
                        return updated;
                    });
                }
                return;
            }
        });

        return () => {
            unsubscribeThreads();
        };
    }, [threadId, applyPendingDeletions, markMessageDeleting, setActivePath, findMessageIndex]);

    const handleModelChange = useCallback(
        (modelId: string) => {
            if (modelId) {
                setSelectedModel(modelId);
                // Record model usage when user selects it
                recordModelUsage(modelId);
            }
        },
        [recordModelUsage]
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

    return (
        <Layout chatThreadInfo={chatThreadInfo} showBottomShadow={showBottomShadow} rightPanel={rightPanelContent}>
            <div className="h-full">
                {React.isValidElement(children)
                    ? React.cloneElement(children, {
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
                      })
                    : children}
            </div>
        </Layout>
    );
}
