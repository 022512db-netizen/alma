import { createContext } from 'react';
import type { ChatSplitBranch, ChatSplitSide } from '@/lib/chatSplit';

/**
 * Which conversation pane a ChatLayout / Chat instance is. The routed pane has
 * no provider (or `secondary: false`) and reads its thread from the URL; the
 * split panes opened by dropping threads beside it carry their thread here
 * and stay clear of the window-wide chrome (artifact rail, resources button).
 */
export interface ThreadPaneContextValue {
    threadId: string | undefined;
    secondary: boolean;
    /** The split tree of panes sharing this window, if the routed thread is in one. */
    tree: ChatSplitBranch | null;
    /**
     * Whether `threadId` may open on `side` of this pane right now: there is
     * room for one more pane that way, or the thread is already there and
     * would only move.
     */
    canSplit: (side: ChatSplitSide, threadId: string) => boolean;
    /** Open `threadId` on `side` of the pane showing `anchorThreadId`. */
    dropThread: (anchorThreadId: string, threadId: string, side: ChatSplitSide) => void;
    /** Take the pane showing `threadId` out of the window. */
    closePane: (threadId: string) => void;
}

export const ThreadPaneContext = createContext<ThreadPaneContextValue | null>(null);
