import { useEffect, useRef } from 'react';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import type { BroadcastMessage } from '@/types';
import { useOpenReference } from './useOpenReference';

/**
 * Routes `reference_open` broadcasts (`alma ref open <uri>` from the model or a
 * terminal) on pages that do not own the thread WebSocket handler themselves
 * (Chat.tsx handles the event inline). Mount once per such page.
 */
export function ReferenceOpenListener() {
    const openReference = useOpenReference();
    const ref = useRef(openReference);
    ref.current = openReference;
    useEffect(() => {
        return chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type !== 'reference_open') return;
            const data = message.data as { uri?: string };
            if (data?.uri) void ref.current(data.uri);
        });
    }, []);
    return null;
}
