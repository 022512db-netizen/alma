import { toolHooksContext } from './toolHooks';
import { getCurrentThreadId } from './todoState';

/**
 * Runtime context for bash streaming output.
 * This is set by the server before streaming starts and read by the Bash tool.
 */
export interface BashStreamingContext {
    threadId: string;
    messageId: string;
    /**
     * Broadcast bash streaming output.
     * The target message ID is provided by the current execution context.
     * @param toolCallId - The tool call ID from bash.ts
     * @param partIndex - The part index in the message parts array
     * @param chunk - The streaming output chunk
     */
    broadcastBashStream: (messageId: string, toolCallId: string, partIndex: number, chunk: { stdout?: string; stderr?: string }) => void;
    /**
     * Broadcast updates for bash tool part metadata/state.
     * Supports partIndex=-1 and toolCallId fallback matching on the frontend.
     */
    broadcastBashPartUpdate: (messageId: string, toolCallId: string, partIndex: number, updates: Record<string, unknown>) => void;
}

// Map of threadId to context (for concurrent generations)
const threadContextMap = new Map<string, BashStreamingContext>();

/**
 * Streaming route for Bash calls made by a subagent. A subagent's transcript is
 * addressed by its own message id and has its own lifetime — a background agent
 * keeps running after the turn that dispatched it ends and its thread context
 * is cleared — so it must not borrow the parent generation's context. The
 * server registers this once; the subagent id in the hooks context is the
 * whole routing key.
 */
export interface SubagentBashStreamingContext {
    broadcastBashStream: (subagentMessageId: string, toolCallId: string, partIndex: number, chunk: { stdout?: string; stderr?: string }) => void;
    broadcastBashPartUpdate: (subagentMessageId: string, toolCallId: string, partIndex: number, updates: Record<string, unknown>) => void;
}

let subagentContext: SubagentBashStreamingContext | null = null;

export function setSubagentBashStreamingContext(context: SubagentBashStreamingContext | null): void {
    subagentContext = context;
}

/**
 * Set the bash streaming context for a thread (called by server before streamText)
 */
export function setBashStreamingContextForThread(threadId: string, context: BashStreamingContext): void {
    threadContextMap.set(threadId, context);
}

/**
 * Get the bash streaming context for a thread
 */
export function getBashStreamingContextForThread(threadId: string): BashStreamingContext | null {
    return threadContextMap.get(threadId) || null;
}

/**
 * Clear the bash streaming context for a thread (called when generation completes)
 */
export function clearBashStreamingContextForThread(threadId: string): void {
    threadContextMap.delete(threadId);
}

// ============================================================================
// Bash streaming callback provider for Bash tool
// ============================================================================

export interface BashStreamingInfo {
    threadId: string;
    messageId: string;
    onStream: (toolCallId: string, partIndex: number, chunk: { stdout?: string; stderr?: string }) => void;
    onPartUpdate: (toolCallId: string, partIndex: number, updates: Record<string, unknown>) => void;
}

/**
 * Get the bash streaming info for the current thread.
 * Called by the Bash tool to get streaming context.
 *
 * Uses toolHooksContext (AsyncLocalStorage-based) to get the threadId,
 * ensuring correct thread association even when user switches threads
 * during tool execution. Falls back to getCurrentThreadId() for backward
 * compatibility when no tool hooks context is available.
 */
export function getBashStreamingInfo(): BashStreamingInfo | null {
    // Prefer AsyncLocalStorage-based context for proper isolation during concurrent requests
    const hooksContext = toolHooksContext.getContext();

    if (hooksContext?.sessionId?.startsWith('subagent:') && hooksContext.messageId && hooksContext.threadId && subagentContext) {
        const { threadId, messageId } = hooksContext;
        const route = subagentContext;
        return {
            threadId,
            messageId,
            onStream: (toolCallId, partIndex, chunk) => route.broadcastBashStream(messageId, toolCallId, partIndex, chunk),
            onPartUpdate: (toolCallId, partIndex, updates) => route.broadcastBashPartUpdate(messageId, toolCallId, partIndex, updates),
        };
    }

    let threadId = hooksContext?.threadId ?? getCurrentThreadId();

    if (!threadId) {
        // AsyncLocalStorage context was lost (can happen when AI SDK calls tool execute
        // across async boundaries). Fall back to the only active streaming context if
        // there is exactly one — this is the common case (single active generation).
        if (threadContextMap.size === 1) {
            threadId = threadContextMap.keys().next().value!;
            console.warn(`[BashStreamingContext] AsyncLocalStorage context lost, falling back to single active thread: ${threadId}`);
        } else if (threadContextMap.size > 1) {
            console.warn(
                `[BashStreamingContext] AsyncLocalStorage context lost and ${threadContextMap.size} active threads — cannot determine which thread this tool belongs to`
            );
            return null;
        } else {
            return null;
        }
    }

    const threadContext = getBashStreamingContextForThread(threadId);
    if (!threadContext) {
        // This is normal - bash streaming context is not always set
        // (e.g., during initial setup or background commands)
        return null;
    }

    const messageId = hooksContext?.messageId || threadContext.messageId;
    if (!messageId) {
        console.warn('[BashStreamingContext] No current message ID set for thread:', threadId);
        return null;
    }

    return {
        threadId,
        messageId,
        onStream: (toolCallId, partIndex, chunk) => threadContext.broadcastBashStream(messageId, toolCallId, partIndex, chunk),
        onPartUpdate: (toolCallId, partIndex, updates) => threadContext.broadcastBashPartUpdate(messageId, toolCallId, partIndex, updates),
    };
}
