import { useSyncExternalStore } from 'react';
import type { ChatSplitBranch } from '@/lib/chatSplit';
import { getChatSplitTreeStore, treeOf, type ChatSplitTrees } from '@/lib/chatSplitTrees';

/** The remembered split trees, live: sidebar rows and the split host read the same list. */
export function useChatSplitTrees(): ChatSplitTrees {
    const store = getChatSplitTreeStore();
    return useSyncExternalStore(store.subscribe, store.get, store.get);
}

/** The tree `threadId` opens with, if it is in one. */
export function useChatSplitTree(threadId: string): ChatSplitBranch | null {
    return treeOf(useChatSplitTrees(), threadId);
}
