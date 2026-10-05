import { ReactNode, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation } from 'react-router-dom';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import type { BroadcastMessage, GenerationCompletedData } from '@/services';
import { UnreadThreadsContext } from './unreadThreadsContextDef';

const STORAGE_KEY = 'alma.unreadThreadIds';

function loadInitial(): Set<string> {
    try {
        const raw = window.localStorage?.getItem(STORAGE_KEY);
        if (!raw) return new Set();
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) {
            return new Set(parsed.filter((id): id is string => typeof id === 'string'));
        }
    } catch {
        /* localStorage can be unavailable / corrupted; fall through */
    }
    return new Set();
}

function persist(ids: Set<string>): void {
    try {
        window.localStorage?.setItem(STORAGE_KEY, JSON.stringify([...ids]));
    } catch {
        /* ignore persistence failures */
    }
}

function threadIdFromPath(pathname: string): string | null {
    if (!pathname.startsWith('/chat/')) return null;
    const id = pathname.slice('/chat/'.length);
    return id.length > 0 ? id : null;
}

/**
 * Tracks chat threads whose background generation completed while the user
 * wasn't looking, so the sidebar can show an unread "blue dot" reminder
 * (mirrors Codex's unread-thread indicator). State is persisted to
 * localStorage so reminders survive reloads.
 */
export function UnreadThreadsProvider({ children }: { children: ReactNode }) {
    const location = useLocation();
    const [unreadIds, setUnreadIds] = useState<Set<string>>(loadInitial);

    const activeThreadId = threadIdFromPath(location.pathname);
    const activeThreadIdRef = useRef<string | null>(activeThreadId);
    activeThreadIdRef.current = activeThreadId;

    const markRead = useCallback((threadId: string) => {
        setUnreadIds(prev => {
            if (!prev.has(threadId)) return prev;
            const next = new Set(prev);
            next.delete(threadId);
            persist(next);
            return next;
        });
    }, []);

    const markUnread = useCallback((threadId: string) => {
        setUnreadIds(prev => {
            if (prev.has(threadId)) return prev;
            const next = new Set(prev);
            next.add(threadId);
            persist(next);
            return next;
        });
    }, []);

    // Opening a thread (navigating to its route) clears its unread mark.
    useEffect(() => {
        if (activeThreadId) {
            markRead(activeThreadId);
        }
    }, [activeThreadId, markRead]);

    // A completion is "unread" unless the user is actively looking at that
    // thread (its route is active AND the window currently has focus).
    useEffect(() => {
        const unsubscribe = chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type === 'generation_completed') {
                const data = message.data as GenerationCompletedData;
                if (!data?.threadId || data.quiet) return;
                const isViewing = data.threadId === activeThreadIdRef.current && typeof document !== 'undefined' && document.hasFocus();
                if (!isViewing) {
                    markUnread(data.threadId);
                }
            } else if (message.type === 'thread_deleted') {
                const data = message.data as { id?: string };
                if (data?.id) markRead(data.id);
            }
        });
        return unsubscribe;
    }, [markRead, markUnread]);

    // Returning focus to the window while viewing a thread clears its mark
    // (handles completions that arrived while the window was in the background).
    useEffect(() => {
        const onFocus = () => {
            const id = activeThreadIdRef.current;
            if (id) markRead(id);
        };
        window.addEventListener('focus', onFocus);
        return () => window.removeEventListener('focus', onFocus);
    }, [markRead]);

    const value = useMemo(
        () => ({
            unreadIds,
            unreadCount: unreadIds.size,
            markRead,
            markUnread,
        }),
        [unreadIds, markRead, markUnread]
    );

    return <UnreadThreadsContext.Provider value={value}>{children}</UnreadThreadsContext.Provider>;
}
