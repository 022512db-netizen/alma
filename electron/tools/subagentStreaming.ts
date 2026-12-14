import type { SubagentStreamContext, SubagentStreamPayload, SubagentMessageAddedPayload, SubagentStreamEventType } from '../streaming-delta-types';

// Re-export types for convenience
export type { SubagentStreamContext, SubagentStreamPayload, SubagentMessageAddedPayload, SubagentStreamEventType };

/**
 * Callback type for streaming progress
 */
export type SubagentStreamCallback = (eventType: SubagentStreamEventType, payload: SubagentStreamPayload | SubagentMessageAddedPayload) => void;

/**
 * Options for subagent execution with streaming
 */
export interface SubagentExecutionOptions {
    maxSteps?: number;
    threadId?: string;
    parentMessageId?: string;
    parentToolCallId?: string;
    abortSignal?: AbortSignal;
    onActivity?: () => void;
    onStreamProgress?: SubagentStreamCallback;
}

/**
 * Generate a unique subagent message ID
 */
export function generateSubagentMessageId(taskId: string): string {
    return `subagent-${taskId}-${Date.now()}`;
}

/**
 * Create a SubagentStreamContext from execution options
 */
export function createSubagentContext(taskId: string, threadId: string, parentMessageId: string, parentToolCallId?: string): SubagentStreamContext {
    return {
        taskId,
        threadId,
        parentMessageId,
        parentToolCallId,
        subagentMessageId: generateSubagentMessageId(taskId),
    };
}
