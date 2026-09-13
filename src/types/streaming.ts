/**
 * Frontend streaming delta types.
 * These types mirror the backend definitions for type safety.
 */

import type { UIMessage } from 'ai';
import type { ChatMessageMetadata } from 'electron/database-schema';

// UIPart is the type of elements in UIMessage.parts
export type UIPart = NonNullable<UIMessage['parts']>[number];

/**
 * Delta operation types for granular message streaming updates.
 */
export type DeltaOperationType =
    | 'text_append'
    | 'text_done'
    | 'part_add'
    | 'part_update'
    | 'tool_input_append'
    | 'tool_output_set'
    | 'tool_output_streaming'
    | 'metadata_update';

/**
 * Base interface for all delta operations
 */
export interface BaseDelta {
    type: DeltaOperationType;
    messageId: string;
    threadId: string;
    seq: number;
}

export interface TextAppendDelta extends BaseDelta {
    type: 'text_append';
    partIndex: number;
    partType: 'text' | 'reasoning';
    text: string;
}

export interface TextDoneDelta extends BaseDelta {
    type: 'text_done';
    partIndex: number;
    partType: 'text' | 'reasoning';
}

export interface PartAddDelta extends BaseDelta {
    type: 'part_add';
    part: UIPart;
}

export interface PartUpdateDelta extends BaseDelta {
    type: 'part_update';
    partIndex: number;
    toolCallId?: string; // Optional fallback locator when partIndex is unknown
    updates: Record<string, unknown>;
}

export interface ToolInputAppendDelta extends BaseDelta {
    type: 'tool_input_append';
    partIndex: number;
    inputKey: string;
    text: string;
}

export interface ToolOutputSetDelta extends BaseDelta {
    type: 'tool_output_set';
    partIndex: number;
    output: unknown;
    state: string;
    errorText?: string;
    /** Final tool input fields sent with the terminal state transition. */
    input?: unknown;
    /** ACP: parent Task tool call id, backfilled after part creation (subagent nesting). */
    parentToolCallId?: string;
    /** ACP: the Task launched a background agent — UI shows Running while the turn streams. */
    asyncAgentLaunched?: boolean;
}

export interface ToolOutputStreamingDelta extends BaseDelta {
    type: 'tool_output_streaming';
    partIndex: number;
    toolCallId: string;
    stream: {
        stdout?: string;
        stderr?: string;
    };
}

export interface MetadataUpdateDelta extends BaseDelta {
    type: 'metadata_update';
    metadata: Partial<ChatMessageMetadata>;
}

export type MessageDelta =
    | TextAppendDelta
    | TextDoneDelta
    | PartAddDelta
    | PartUpdateDelta
    | ToolInputAppendDelta
    | ToolOutputSetDelta
    | ToolOutputStreamingDelta
    | MetadataUpdateDelta;

/**
 * Payload for message_delta WebSocket event
 */
export interface MessageDeltaPayload {
    messageId: string;
    threadId: string;
    deltas: MessageDelta[];
}

// ============================================================================
// Subagent Streaming Types
// ============================================================================

/**
 * Context for subagent streaming - links subagent messages to parent
 */
export interface SubagentStreamContext {
    taskId: string; // Task ID for this subagent
    threadId: string; // Parent thread ID
    parentMessageId: string; // Parent assistant message ID (database ID)
    parentToolCallId?: string; // The tool-Task part's toolCallId (set when available)
    subagentMessageId: string; // Generated ID for subagent's response message
}

/**
 * Payload for subagent streaming events
 */
export interface SubagentStreamPayload {
    context: SubagentStreamContext;
    deltas: MessageDelta[]; // Reuse existing delta types
    /** subagent_message_completed only: the final message, storage-truncated server-side. */
    finalMessage?: UIMessage;
}

/**
 * Payload for subagent message added event
 */
export interface SubagentMessageAddedPayload {
    context: SubagentStreamContext;
    message: UIMessage;
}

/**
 * Event types for subagent streaming
 */
export type SubagentStreamEventType =
    | 'subagent_message_added' // Initial subagent message created
    | 'subagent_message_delta' // Incremental update to subagent message
    | 'subagent_message_completed'; // Subagent finished execution

/**
 * State for tracking subagent messages
 */
export interface SubagentMessage {
    taskId: string;
    message: UIMessage;
    isStreaming: boolean;
    parentMessageId: string;
    parentToolCallId?: string;
}
