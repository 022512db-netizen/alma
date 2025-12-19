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
export type DeltaOperationType = 'text_append' | 'text_done' | 'part_add' | 'part_update' | 'tool_input_append' | 'tool_output_set' | 'metadata_update';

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
}

export interface MetadataUpdateDelta extends BaseDelta {
    type: 'metadata_update';
    metadata: Partial<ChatMessageMetadata>;
}

export type MessageDelta = TextAppendDelta | TextDoneDelta | PartAddDelta | PartUpdateDelta | ToolInputAppendDelta | ToolOutputSetDelta | MetadataUpdateDelta;

/**
 * Payload for message_delta WebSocket event
 */
export interface MessageDeltaPayload {
    messageId: string;
    threadId: string;
    deltas: MessageDelta[];
}
