import { useContext } from 'react';
import { UnreadThreadsContext, UnreadThreadsContextValue } from './unreadThreadsContextDef';

const EMPTY_VALUE: UnreadThreadsContextValue = {
    unreadIds: new Set(),
    unreadCount: 0,
    markRead: () => {},
    markUnread: () => {},
};

/**
 * Access the unread-completed-threads state. Returns a no-op fallback when
 * used outside an UnreadThreadsProvider (e.g. in secondary windows) so that
 * shared components don't crash there.
 */
export function useUnreadThreads(): UnreadThreadsContextValue {
    return useContext(UnreadThreadsContext) ?? EMPTY_VALUE;
}
