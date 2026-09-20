import { createContext } from 'react';
import type { ChatSplit } from '@/lib/chatSplit';

/**
 * Which conversation pane a ChatLayout / Chat instance is. The routed pane has
 * no provider (or `secondary: false`) and reads its thread from the URL; the
 * split pane opened by dropping a thread beside it carries the thread here
 * and stays clear of the window-wide chrome (artifact rail, resources button).
 */
export interface ThreadPaneContextValue {
    threadId: string | undefined;
    secondary: boolean;
    /** The split currently open in this window, if any. */
    split: ChatSplit | null;
    setSplit: (split: ChatSplit | null) => void;
}

export const ThreadPaneContext = createContext<ThreadPaneContextValue | null>(null);
