import type { UIMessage } from 'ai';
import type { ChatMessageMetadata } from './database-schema';

// UIPart is the type of elements in UIMessage.parts
export type UIPart = NonNullable<UIMessage['parts']>[number];

/**
 * Delta operation types for granular message streaming updates.
 * Instead of sending full messages on each update, we send only the changes.
 */
export type DeltaOperationType =
    | 'text_append' // Append text to text/reasoning part
    | 'text_done' // Mark text/reasoning as done
    | 'part_add' // Add new part (tool, file, step-start)
    | 'part_update' // Update part properties (tool state, etc.)
    | 'tool_input_append' // Append to tool input (streaming tool args)
    | 'tool_output_set' // Set tool output when complete
    | 'tool_output_streaming' // Streaming tool output (stdout/stderr) during execution
    | 'metadata_update'; // Update message metadata

/**
 * Base interface for all delta operations
 */
export interface BaseDelta {
    type: DeltaOperationType;
    messageId: string;
    threadId: string;
    seq: number; // Sequence number for ordering and gap detection
    streamEpoch?: string; // Unique epoch for one streaming tracker instance
}

/**
 * Append text to an existing text or reasoning part
 */
export interface TextAppendDelta extends BaseDelta {
    type: 'text_append';
    partIndex: number;
    partType: 'text' | 'reasoning';
    text: string; // Text to append (NOT full text)
}

/**
 * Mark a text or reasoning part as done (state: streaming -> done)
 */
export interface TextDoneDelta extends BaseDelta {
    type: 'text_done';
    partIndex: number;
    partType: 'text' | 'reasoning';
}

/**
 * Add a new part to the message
 */
export interface PartAddDelta extends BaseDelta {
    type: 'part_add';
    partIndex?: number; // Explicit target index for idempotent insertion
    part: UIPart; // Complete new part
}

/**
 * Update properties of an existing part
 */
export interface PartUpdateDelta extends BaseDelta {
    type: 'part_update';
    partIndex: number;
    toolCallId?: string; // Optional fallback locator when partIndex is not stable/known
    updates: Record<string, unknown>; // Properties to merge
}

/**
 * Append to tool input (for streaming tool arguments like Write content)
 */
export interface ToolInputAppendDelta extends BaseDelta {
    type: 'tool_input_append';
    partIndex: number;
    inputKey: string; // e.g., 'content', 'file_path'
    text: string; // Text to append to input[inputKey]
}

/**
 * Set tool output when execution completes
 */
export interface ToolOutputSetDelta extends BaseDelta {
    type: 'tool_output_set';
    partIndex: number;
    output: unknown; // Tool result
    state: string; // 'complete' | 'error' | etc.
    errorText?: string;
    /**
     * The tool's final input, sent once on the terminal transition. Belt to the
     * append path's braces: whatever the incremental deltas could not carry
     * (or dropped for size) is correct here at the moment the tool completes,
     * so a widget never sits on stale/empty args while its row shows done.
     */
    input?: unknown;
    /** ACP: parent Task tool call id, backfilled after part creation (subagent nesting). */
    parentToolCallId?: string;
    /** ACP: the Task launched a background agent — UI shows Running while the turn streams. */
    asyncAgentLaunched?: boolean;
}

/**
 * Streaming tool output during execution (stdout/stderr)
 */
export interface ToolOutputStreamingDelta extends BaseDelta {
    type: 'tool_output_streaming';
    partIndex: number;
    toolCallId: string;
    stream: {
        stdout?: string;
        stderr?: string;
    };
}

/**
 * Update message-level metadata
 */
export interface MetadataUpdateDelta extends BaseDelta {
    type: 'metadata_update';
    metadata: Partial<ChatMessageMetadata>;
}

/**
 * Union type of all possible delta operations
 */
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

/**
 * Internal state for tracking streaming progress per message
 */
export interface StreamingState {
    messageId: string;
    threadId: string;
    lastSeq: number;
    lastParts: UIPart[];
    lastPartsJson: string[]; // JSON stringified parts for deep comparison
    lastMetadata?: ChatMessageMetadata;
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
    /** The model the run got ("providerId:modelId", else the model id), once it is resolved. */
    model?: string;
    /** The reasoning effort sent with it; unset = the provider's default. */
    reasoningEffort?: string;
}

/**
 * Payload for subagent streaming events
 */
export interface SubagentStreamPayload {
    context: SubagentStreamContext;
    deltas: MessageDelta[]; // Reuse existing delta types
    finalMessage?: UIMessage; // Included in subagent_message_completed for persistence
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
