import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import type { AttachmentDraft } from '@/lib/attachmentUtils';
import type { QueuedMessage } from '@/types/chat';
import type { ComposerReferenceToken } from '@/lib/references/core';

export interface ThreadState {
    input: string;
    isLoading: boolean;
    attachedFiles: AttachmentDraft[];
    selectedTools: ExtendedToolSelectionMode | undefined; // undefined means user hasn't set tools yet
    selectedMCPServers: string[];
    reasoningEffort: ReasoningEffort;
    queuedMessages: QueuedMessage[];
    /** `@label` → alma:// token table for the draft in `input` (see lib/references). */
    referenceTokens?: ComposerReferenceToken[];
}

// Per-thread state storage (shared between Chat page and other components)
export const threadStates = new Map<string, ThreadState>();

// Set thread loading state from outside (e.g., prompt app runner)
export function setThreadLoadingState(threadId: string, isLoading: boolean): void {
    const current = threadStates.get(threadId);
    if (current) {
        threadStates.set(threadId, { ...current, isLoading });
    } else {
        threadStates.set(threadId, {
            input: '',
            isLoading,
            attachedFiles: [],
            selectedTools: undefined, // undefined means user hasn't set tools yet
            selectedMCPServers: [],
            reasoningEffort: 'medium',
            queuedMessages: [],
        });
    }
}
