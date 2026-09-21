import { useSyncExternalStore } from 'react';
import { getChatSplitPairStore, type ChatSplitPair, type ChatSplitPairs } from '@/lib/chatSplitPairs';

/** The remembered split pairings, live: sidebar rows and the split host read the same map. */
export function useChatSplitPairs(): ChatSplitPairs {
    const store = getChatSplitPairStore();
    return useSyncExternalStore(store.subscribe, store.get, store.get);
}

/** The thread `threadId` opens beside, if it has one. */
export function useChatSplitPartner(threadId: string): ChatSplitPair | null {
    return useChatSplitPairs()[threadId] ?? null;
}
