import { useEffect } from 'react';
import { useSWRConfig } from 'swr';
import { newChatThreadManager as chatThreadManager, type ChatThreadWithMessages } from '@/lib/newChatThreads';
import type { BroadcastMessage } from '@/types';

/**
 * Headless, always-mounted sync between generation WS events and the per-thread
 * SWR caches (`thread-<id>`).
 *
 * Thread caches use revalidateIfStale: false, so a snapshot cached mid-turn stays
 * stale forever unless something patches it: `isGenerating` remains true after a
 * background completion (composer stuck on Stop when the user returns) or false
 * during a running turn's pre-stream window (composer wrongly sendable). Route
 * components can't own this — completions must patch the cache even when no chat
 * route is mounted (user on the home screen), which is exactly when the stale
 * flag used to survive. Only isGenerating (and the model a turn starts on) is touched; cached messages
 * and accumulated deltas are preserved.
 */
export function ThreadGenerationCacheSync() {
    const { mutate } = useSWRConfig();

    useEffect(() => {
        const unsubscribe = chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type === 'thread_generating') {
                const threadData = message.data as { id: string; isGenerating: boolean; model?: string; ephemeralModel?: boolean };
                if (!threadData?.id) return;
                // A turn start carries the model the server just persisted for the thread
                // (a regen on a newly picked model): a cached snapshot still holding the
                // old one would hand it back to the picker on switch-back.
                // An ephemeral model (image gen) is used for one turn and never persisted.
                const model = threadData.isGenerating && !threadData.ephemeralModel ? threadData.model : undefined;
                void mutate(
                    `thread-${threadData.id}`,
                    (current: ChatThreadWithMessages | undefined) => {
                        if (!current) return current;
                        const modelChanged = !!model && current.model !== model;
                        if (current.isGenerating === threadData.isGenerating && !modelChanged) return current;
                        return { ...current, isGenerating: threadData.isGenerating, ...(modelChanged ? { model } : {}) };
                    },
                    { revalidate: false }
                );
            } else if (message.type === 'generating_snapshot') {
                // Server pushes this on WS (re)connect — events broadcast while the
                // socket was down are lost, so reconcile every cached thread against it.
                const ids = new Set((message.data as { ids?: string[] })?.ids ?? []);
                void mutate(
                    key => typeof key === 'string' && key.startsWith('thread-'),
                    (current: ChatThreadWithMessages | undefined) => {
                        if (!current?.id) return current;
                        const isGen = ids.has(current.id);
                        return current.isGenerating === isGen ? current : { ...current, isGenerating: isGen };
                    },
                    { revalidate: false }
                );
            }
        });
        return unsubscribe;
    }, [mutate]);

    return null;
}
