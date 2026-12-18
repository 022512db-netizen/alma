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
/**
 * Names the model and reasoning effort a run got on its stream context, so
 * the Task card can show them beside the run time: a subagent handed another
 * model than the one asked for went unnoticed (Discord: xiaoyumuxi).
 */
export function labelSubagentContext(context: SubagentStreamContext | null | undefined, model: string | null | undefined, effort: string | null | undefined): void {
    if (!context) return;
    const m = model?.trim();
    if (m) context.model = m;
    const e = effort?.trim();
    if (e) context.reasoningEffort = e;
}

export function createSubagentContext(taskId: string, threadId: string, parentMessageId: string, parentToolCallId?: string): SubagentStreamContext {
    return {
        taskId,
        threadId,
        parentMessageId,
        parentToolCallId,
        subagentMessageId: generateSubagentMessageId(taskId),
    };
}
