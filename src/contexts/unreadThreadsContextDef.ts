import { createContext } from 'react';

export interface UnreadThreadsContextValue {
    /** Set of thread IDs that finished generating in the background and haven't been viewed yet. */
    unreadIds: Set<string>;
    /** Number of unread completed threads. */
    unreadCount: number;
    /** Clear the unread mark for a thread (e.g. when the user opens it). */
    markRead: (threadId: string) => void;
    /** Mark a thread as having an unread completion. */
    markUnread: (threadId: string) => void;
}

export const UnreadThreadsContext = createContext<UnreadThreadsContextValue | null>(null);
