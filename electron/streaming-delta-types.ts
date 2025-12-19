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
    | 'metadata_update'; // Update message metadata

/**
 * Base interface for all delta operations
 */
export interface BaseDelta {
    type: DeltaOperationType;
    messageId: string;
    threadId: string;
    seq: number; // Sequence number for ordering and gap detection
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
    part: UIPart; // Complete new part
}

/**
 * Update properties of an existing part
 */
export interface PartUpdateDelta extends BaseDelta {
    type: 'part_update';
    partIndex: number;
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
export type MessageDelta = TextAppendDelta | TextDoneDelta | PartAddDelta | PartUpdateDelta | ToolInputAppendDelta | ToolOutputSetDelta | MetadataUpdateDelta;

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
