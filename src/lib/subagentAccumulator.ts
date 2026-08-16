/**
 * SubagentAccumulator handles incremental subagent message updates from the WebSocket.
 * Subagent messages are tracked by taskId and associated with their parent tool call.
 */

import type { UIMessage } from 'ai';
import type { MessageDelta, SubagentMessage, SubagentStreamPayload, SubagentMessageAddedPayload, SubagentStreamContext, UIPart } from '@/types/streaming';

interface SubagentAccumulatorState {
    taskId: string;
    threadId: string;
    message: UIMessage;
    parentMessageId: string;
    parentToolCallId?: string;
    subagentMessageId: string;
    lastSeq: number;
    pendingDeltas: MessageDelta[];
    isStreaming: boolean;
}

class SubagentAccumulatorClass {
    private accumulators = new Map<string, SubagentAccumulatorState>();

    // Callback for notifying React of state changes
    private onChange?: (taskId: string, message: SubagentMessage) => void;

    /**
     * Set the callback for when a subagent message changes
     */
    setOnChange(callback: (taskId: string, message: SubagentMessage) => void): void {
        this.onChange = callback;
    }

    /**
     * Initialize accumulator with a full message (from subagent_message_added)
     */
    initMessage(payload: SubagentMessageAddedPayload): void {
        const { context, message } = payload;

        this.accumulators.set(context.taskId, {
            taskId: context.taskId,
            threadId: context.threadId,
            message: structuredClone(message),
            parentMessageId: context.parentMessageId,
            parentToolCallId: context.parentToolCallId,
            subagentMessageId: context.subagentMessageId,
            lastSeq: 0,
            pendingDeltas: [],
            isStreaming: true,
        });

        this.notifyChange(context.taskId);
    }

    /**
     * Check if a subagent is being tracked
     */
    hasSubagent(taskId: string): boolean {
        return this.accumulators.has(taskId);
    }

    /**
     * Apply deltas to the accumulated subagent message
     */
    applyDeltas(payload: SubagentStreamPayload): void {
        const { context, deltas } = payload;
        let acc = this.accumulators.get(context.taskId);

        // If accumulator doesn't exist (e.g., after page refresh), create it from context
        if (!acc) {
            console.log(`[SubagentAccumulator] Task ${context.taskId} not found, creating from delta context`);
            const newAcc: SubagentAccumulatorState = {
                taskId: context.taskId,
                threadId: context.threadId,
                message: {
                    id: context.subagentMessageId,
                    role: 'assistant' as const,
                    parts: [],
                },
                parentMessageId: context.parentMessageId,
                parentToolCallId: context.parentToolCallId,
                subagentMessageId: context.subagentMessageId,
                lastSeq: 0,
                pendingDeltas: [],
                isStreaming: true,
            };
            this.accumulators.set(context.taskId, newAcc);
            acc = newAcc;
        }

        // Sort deltas by sequence number
        const sorted = [...deltas].sort((a, b) => a.seq - b.seq);

        let hasChanges = false;
        for (const delta of sorted) {
            // Skip if already applied
            if (delta.seq <= acc.lastSeq) {
                continue;
            }

            // Handle out-of-order deltas
            if (acc.lastSeq > 0 && delta.seq > acc.lastSeq + 1) {
                acc.pendingDeltas.push(delta);
                continue;
            }

            this.applyDelta(acc.message, delta);
            acc.lastSeq = delta.seq;
            hasChanges = true;

            this.processPendingDeltas(acc);
        }

        if (hasChanges) {
            // Clone message for React state detection
            acc.message = this.cloneMessage(acc.message);
            this.notifyChange(context.taskId);
        }
    }

    /**
     * Mark subagent as completed. When the completed event carries the final
     * message (storage-truncated server-side), it REPLACES the accumulated
     * live transcript: the fat streamed version has no reader anymore — the
     * card renders the same content a reload would show — and dropping it here
     * is what keeps a long multi-subagent turn from pinning every finished
     * transcript in renderer memory until the turn ends.
     */
    completeSubagent(context: SubagentStreamContext, finalMessage?: UIMessage): void {
        const acc = this.accumulators.get(context.taskId);
        if (acc) {
            if (finalMessage && Array.isArray(finalMessage.parts) && finalMessage.parts.length > 0) {
                acc.message = { ...finalMessage, id: acc.message.id };
            }
            acc.isStreaming = false;
            this.notifyChange(context.taskId);
        }
    }

    /**
     * Get all subagent messages for a parent message ID
     */
    getSubagentsByParent(parentMessageId: string): SubagentMessage[] {
        const results: SubagentMessage[] = [];
        for (const acc of this.accumulators.values()) {
            if (acc.parentMessageId === parentMessageId) {
                results.push({
                    taskId: acc.taskId,
                    message: acc.message,
                    isStreaming: acc.isStreaming,
                    parentMessageId: acc.parentMessageId,
                    parentToolCallId: acc.parentToolCallId,
                });
            }
        }
        return results;
    }

    /**
     * Get subagent message by taskId
     */
    getSubagent(taskId: string): SubagentMessage | null {
        const acc = this.accumulators.get(taskId);
        if (!acc) return null;

        return {
            taskId: acc.taskId,
            message: acc.message,
            isStreaming: acc.isStreaming,
            parentMessageId: acc.parentMessageId,
            parentToolCallId: acc.parentToolCallId,
        };
    }

    /**
     * Get all streaming subagent messages for a thread
     * Used to restore state when switching to a generating thread
     */
    getStreamingSubagentsByThread(threadId: string): SubagentMessage[] {
        const results: SubagentMessage[] = [];
        for (const acc of this.accumulators.values()) {
            if (acc.threadId === threadId && acc.isStreaming) {
                results.push({
                    taskId: acc.taskId,
                    message: acc.message,
                    isStreaming: acc.isStreaming,
                    parentMessageId: acc.parentMessageId,
                    parentToolCallId: acc.parentToolCallId,
                });
            }
        }
        return results;
    }

    /**
     * Clean up accumulator for a completed subagent
     */
    cleanup(taskId: string): void {
        this.accumulators.delete(taskId);
    }

    /**
     * Clean up all subagents for a thread
     */
    cleanupByThread(threadId: string): void {
        for (const [taskId, acc] of this.accumulators.entries()) {
            if (acc.threadId === threadId && !acc.isStreaming) {
                this.accumulators.delete(taskId);
            }
        }
    }

    private cloneMessage(message: UIMessage): UIMessage {
        const clonedParts = (message.parts || []).map(part => {
            const cloned = { ...part } as Record<string, unknown>;
            if ('input' in part && part.input && typeof part.input === 'object') {
                cloned.input = { ...part.input };
            }
            if ('output' in part && part.output && typeof part.output === 'object') {
                cloned.output = Array.isArray(part.output) ? [...part.output] : { ...part.output };
            }
            return cloned as UIPart;
        });

        return {
            ...message,
            parts: clonedParts,
        };
    }

    private applyDelta(message: UIMessage, delta: MessageDelta): void {
        const parts = (message.parts || []) as UIPart[];

        switch (delta.type) {
            case 'text_append': {
                const part = parts[delta.partIndex] as { type: string; text?: string };
                if (part && (part.type === 'text' || part.type === 'reasoning')) {
                    part.text = (part.text || '') + delta.text;
                }
                break;
            }

            case 'text_done': {
                const part = parts[delta.partIndex] as { type: string; state?: string };
                if (part) {
                    part.state = 'done';
                }
                break;
            }

            case 'part_add': {
                parts.push(structuredClone(delta.part));
                break;
            }

            case 'part_update': {
                let partIndex = delta.partIndex;
                if (partIndex === -1 && delta.toolCallId) {
                    partIndex = parts.findIndex(
                        (p: UIPart) => p && typeof p === 'object' && 'toolCallId' in p && (p as { toolCallId: string }).toolCallId === delta.toolCallId
                    );
                }
                if (partIndex === -1) {
                    break;
                }
                const part = parts[partIndex] as Record<string, unknown>;
                if (part) {
                    Object.assign(part, delta.updates);
                }
                break;
            }

            case 'tool_input_append': {
                const part = parts[delta.partIndex] as { type: string; input?: Record<string, string> };
                if (part && part.type?.startsWith('tool-')) {
                    if (!part.input) part.input = {};
                    part.input[delta.inputKey] = (part.input[delta.inputKey] || '') + delta.text;
                }
                break;
            }

            case 'tool_output_set': {
                const part = parts[delta.partIndex] as { type: string; output?: unknown; state?: string; errorText?: string };
                if (part && part.type?.startsWith('tool-')) {
                    part.output = delta.output;
                    part.state = delta.state;
                    if (delta.errorText) {
                        part.errorText = delta.errorText;
                    }
                }
                break;
            }

            case 'metadata_update': {
                // Subagent messages don't have metadata in the same way
                break;
            }
        }

        message.parts = parts;
    }

    private processPendingDeltas(acc: SubagentAccumulatorState): void {
        let processed = true;
        while (processed) {
            processed = false;
            const idx = acc.pendingDeltas.findIndex(d => d.seq === acc.lastSeq + 1);
            if (idx !== -1) {
                const delta = acc.pendingDeltas.splice(idx, 1)[0];
                this.applyDelta(acc.message, delta);
                acc.lastSeq = delta.seq;
                processed = true;
            }
        }
    }

    private notifyChange(taskId: string): void {
        if (this.onChange) {
            const subagent = this.getSubagent(taskId);
            if (subagent) {
                this.onChange(taskId, subagent);
            }
        }
    }
}

// Singleton instance
export const subagentAccumulator = new SubagentAccumulatorClass();
