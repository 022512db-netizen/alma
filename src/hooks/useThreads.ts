import { useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import useSWR, { type KeyedMutator } from 'swr';
import { persistentRetry } from '@/lib/swr-config';
import { newChatThreadManager as chatThreadManager, ChatThread } from '@/lib/newChatThreads';
import { BroadcastMessage, ChatMessage } from '@/services';

export interface TitleGenerationState {
    threadId: string;
    newTitle: string;
}

export interface UseThreadsReturn {
    threads: ChatThread[];
    highlightedThread: string | null;
    generatingTitleThreadIds: Set<string>;
    titleGeneratedMap: Map<string, string>; // threadId -> newTitle
    clearTitleGenerated: (threadId: string) => void;
    triggerTitleAnimation: (threadId: string, newTitle: string) => void;
    deleteThread: (threadId: string, isActive?: boolean) => Promise<boolean>;
    isLoading: boolean;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    error: any;
    mutate: KeyedMutator<ChatThread[]>;
}

const fetchThreads = async (key: string): Promise<ChatThread[]> => {
    const showExternal = key.includes('showExternal=true');
    return chatThreadManager.getThreads(showExternal);
};

export function useThreads(showExternal = false): UseThreadsReturn {
    const navigate = useNavigate();
    const [highlightedThread, setHighlightedThread] = useState<string | null>(null);
    const [generatingTitleThreadIds, setGeneratingTitleThreadIds] = useState<Set<string>>(new Set());
    const [titleGeneratedMap, setTitleGeneratedMap] = useState<Map<string, string>>(new Map());

    const swrKey = showExternal ? 'threads?showExternal=true' : 'threads';
    const { data: threads = [], isLoading, error, mutate } = useSWR(swrKey, fetchThreads, persistentRetry);

    // Track locally deleted threads to avoid unnecessary re-fetches during deletion animation
    const locallyDeletingThreadsRef = useRef<Set<string>>(new Set());

    // Debounced mutate to prevent rapid re-fetches causing flicker
    // Using 300ms debounce to batch multiple rapid updates
    const mutateTimeoutRef = useRef<number | null>(null);
    const debouncedMutate = useCallback(() => {
        if (mutateTimeoutRef.current) {
            clearTimeout(mutateTimeoutRef.current);
        }
        mutateTimeoutRef.current = window.setTimeout(() => {
            mutate();
            mutateTimeoutRef.current = null;
        }, 300);
    }, [mutate]);

    // Cleanup timeout on unmount
    useEffect(() => {
        return () => {
            if (mutateTimeoutRef.current) {
                clearTimeout(mutateTimeoutRef.current);
            }
        };
    }, []);

    const clearTitleGenerated = useCallback((threadId: string) => {
        setTitleGeneratedMap(prev => {
            if (!prev.has(threadId)) return prev;
            const next = new Map(prev);
            next.delete(threadId);
            return next;
        });
    }, []);

    const triggerTitleAnimation = useCallback((threadId: string, newTitle: string) => {
        setTitleGeneratedMap(prev => {
            const next = new Map(prev);
            next.set(threadId, newTitle);
            return next;
        });
    }, []);

    useEffect(() => {
        const unsubscribe = chatThreadManager.addListener((message: BroadcastMessage) => {
            // Skip mutate for locally deleted threads to avoid flicker during deletion animation
            if (message.type === 'thread_deleted') {
                const data = message.data as { id: string };
                if (locallyDeletingThreadsRef.current.has(data.id)) {
                    // Don't mutate for local deletions - the UI already handles it
                    return;
                }
                debouncedMutate();
                return;
            }

            if (message.type === 'thread_created') {
                debouncedMutate();
            }

            // Handle thread_updated with optimistic update to prevent sidebar flicker
            if (message.type === 'thread_updated') {
                const data = message.data as ChatThread;
                mutate(
                    (currentThreads: ChatThread[] | undefined) => {
                        if (!currentThreads) return currentThreads;
                        const exists = currentThreads.some(t => t.id === data.id);
                        if (exists) {
                            return currentThreads.map(t => (t.id === data.id ? { ...t, ...data } : t));
                        }
                        // If thread doesn't exist locally, add it — unless the
                        // list deliberately leaves it out (team channels).
                        if (data.metadata?.teamChannel) return currentThreads;
                        return [data, ...currentThreads];
                    },
                    { revalidate: false }
                );
            }

            // Handle thread_generating with optimistic update instead of full refetch
            // This prevents sidebar flicker when AI starts/stops generating
            if (message.type === 'thread_generating') {
                const data = message.data as { id: string; isGenerating: boolean; model?: string };
                mutate(
                    (currentThreads: ChatThread[] | undefined) => {
                        if (!currentThreads) return currentThreads;
                        return currentThreads.map(t =>
                            t.id === data.id ? { ...t, isGenerating: data.isGenerating, ...(data.model ? { model: data.model } : {}) } : t
                        );
                    },
                    { revalidate: false }
                );
            }

            // Reconcile spinners from the server's connect-time snapshot — events
            // broadcast while the socket was down (reload/drop) never arrive.
            if (message.type === 'generating_snapshot') {
                const ids = new Set((message.data as { ids?: string[] })?.ids ?? []);
                mutate(
                    (currentThreads: ChatThread[] | undefined) => {
                        if (!currentThreads) return currentThreads;
                        return currentThreads.map(t => (t.isGenerating !== ids.has(t.id) ? { ...t, isGenerating: ids.has(t.id) } : t));
                    },
                    { revalidate: false }
                );
            }

            // Handle title generation status
            if (message.type === 'title_generating') {
                const data = message.data as { id: string; isGeneratingTitle: boolean };
                setGeneratingTitleThreadIds(prev => {
                    const next = new Set(prev);
                    if (data.isGeneratingTitle) {
                        next.add(data.id);
                    } else {
                        next.delete(data.id);
                    }
                    return next;
                });
            }

            // Handle title generated - store the new title for animation
            // Use optimistic update instead of refetch to prevent sidebar flicker
            if (message.type === 'title_generated') {
                const data = message.data as { id: string; title: string; isGeneratingTitle: boolean };
                setGeneratingTitleThreadIds(prev => {
                    const next = new Set(prev);
                    next.delete(data.id);
                    return next;
                });
                setTitleGeneratedMap(prev => {
                    const next = new Map(prev);
                    next.set(data.id, data.title);
                    return next;
                });
                // Optimistic update for title change
                mutate(
                    (currentThreads: ChatThread[] | undefined) => {
                        if (!currentThreads) return currentThreads;
                        return currentThreads.map(t => (t.id === data.id ? { ...t, title: data.title } : t));
                    },
                    { revalidate: false }
                );
            }

            if (message.type === 'thread_focus' && (message.data as ChatMessage).threadId) {
                const threadId = (message.data as ChatMessage).threadId;
                setHighlightedThread(threadId);

                setTimeout(() => {
                    setHighlightedThread(null);
                }, 1000);
            }
        });

        return unsubscribe;
    }, [debouncedMutate, mutate]);

    const deleteThread = useCallback(
        async (threadId: string, isActive = false) => {
            // Mark as locally deleting to skip mutate on thread_deleted message
            locallyDeletingThreadsRef.current.add(threadId);

            // Optimistically remove the thread from local data immediately
            // This ensures the thread won't reappear when Sidebar remounts after navigation
            await mutate(
                (currentThreads: ChatThread[] | undefined) => {
                    if (!currentThreads) return currentThreads;
                    return currentThreads.filter(t => t.id !== threadId);
                },
                { revalidate: false }
            );

            const success = await chatThreadManager.deleteThread(threadId);
            if (success && isActive) {
                navigate('/');
            }

            // Clean up after animation completes (750ms + buffer) and trigger final mutate
            setTimeout(() => {
                locallyDeletingThreadsRef.current.delete(threadId);
                // Mutate after animation to sync threads state
                mutate();
            }, 1000);

            return success;
        },
        [navigate, mutate]
    );

    return {
        threads,
        highlightedThread,
        generatingTitleThreadIds,
        titleGeneratedMap,
        clearTitleGenerated,
        triggerTitleAnimation,
        deleteThread,
        isLoading,
        error,
        mutate,
    };
}
