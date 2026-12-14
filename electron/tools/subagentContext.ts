import type { SubagentStreamCallback, SubagentMessageAddedPayload, SubagentStreamPayload } from './subagentStreaming';
import { getCurrentThreadId } from './todoState';
import { toolHooksContext } from './toolHooks';

/**
 * Runtime context for subagent execution.
 * This is set by the server before streaming starts and read by the Task tool.
 */
export interface SubagentRuntimeContext {
    threadId: string;
    currentMessageId: string; // Default assistant message ID for this thread (database ID)
    abortSignal?: AbortSignal; // Signal to abort subagent execution when main generation is stopped
    /** Heartbeat to reset the parent turn's inactivity watchdog while a foreground subagent works. */
    onActivity?: () => void;
    broadcastSubagentEvent: (
        eventType: 'subagent_message_added' | 'subagent_message_delta' | 'subagent_message_completed',
        payload: SubagentStreamPayload | SubagentMessageAddedPayload
    ) => void;
}

// Map of threadId to context (for concurrent generations)
const threadContextMap = new Map<string, SubagentRuntimeContext>();

/**
 * Set the subagent context for a thread (called by server before streamText)
 */
export function setSubagentContextForThread(threadId: string, context: SubagentRuntimeContext): void {
    threadContextMap.set(threadId, context);
}

/**
 * Get the subagent context for a thread
 */
export function getSubagentContextForThread(threadId: string): SubagentRuntimeContext | null {
    return threadContextMap.get(threadId) || null;
}

/**
 * Clear the subagent context for a thread (called when generation completes)
 */
export function clearSubagentContextForThread(threadId: string): void {
    threadContextMap.delete(threadId);
}

/**
 * Clears this subagent context only if it is still the one registered for the
 * thread (so an async resumed subagent never wipes a later turn's context).
 */
export function releaseSubagentContextForThread(threadId: string, context: SubagentRuntimeContext): void {
    if (threadContextMap.get(threadId) === context) {
        threadContextMap.delete(threadId);
    }
}

// ============================================================================
// Subagent execution options provider for Task tool
// ============================================================================

export interface SubagentExecutionInfo {
    threadId: string;
    parentMessageId: string;
    abortSignal?: AbortSignal;
    onActivity?: () => void;
    onStreamProgress: SubagentStreamCallback;
}

/**
 * Get the subagent execution info for the current thread.
 * Called by the Task tool to get streaming context.
 *
 * Uses toolHooksContext (AsyncLocalStorage-based) to get the threadId,
 * ensuring correct thread association even when user switches threads
 * during tool execution. Falls back to getCurrentThreadId() for backward
 * compatibility when no tool hooks context is available.
 */
export function getSubagentExecutionInfo(): SubagentExecutionInfo | null {
    // Prefer AsyncLocalStorage-based context for proper isolation during concurrent requests
    const hooksContext = toolHooksContext.getContext();
    const threadId = hooksContext?.threadId ?? getCurrentThreadId();

    if (!threadId) {
        console.warn('[SubagentContext] No current thread ID set');
        return null;
    }

    const threadContext = getSubagentContextForThread(threadId);
    if (!threadContext) {
        console.warn('[SubagentContext] No thread context found for:', threadId);
        return null;
    }

    const onStreamProgress: SubagentStreamCallback = (eventType, payload) => {
        threadContext.broadcastSubagentEvent(eventType, payload);
    };

    const parentMessageId = hooksContext?.messageId || threadContext.currentMessageId;
    if (!parentMessageId) {
        console.warn('[SubagentContext] No current message ID set for thread:', threadId);
        return null;
    }

    return {
        threadId,
        parentMessageId,
        abortSignal: threadContext.abortSignal,
        onActivity: threadContext.onActivity,
        onStreamProgress,
    };
}
