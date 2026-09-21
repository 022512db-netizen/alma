import { useSyncExternalStore } from 'react';
import type { ChatSplitGroup } from '@/lib/chatSplit';
import { getChatSplitGroupStore, groupOf, type ChatSplitGroups } from '@/lib/chatSplitGroups';

/** The remembered split groups, live: sidebar rows and the split host read the same list. */
export function useChatSplitGroups(): ChatSplitGroups {
    const store = getChatSplitGroupStore();
    return useSyncExternalStore(store.subscribe, store.get, store.get);
}

/** The group `threadId` opens with, if it is in one. */
export function useChatSplitGroup(threadId: string): ChatSplitGroup | null {
    return groupOf(useChatSplitGroups(), threadId);
}
