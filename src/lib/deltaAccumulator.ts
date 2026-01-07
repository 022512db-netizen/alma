/**
 * DeltaAccumulator handles incremental message updates from the WebSocket.
 * Instead of receiving full messages on each streaming update, we receive deltas
 * and accumulate them into the complete message.
 */

import type { ChatMessage } from '@/services';
import type { MessageDelta, MessageDeltaPayload, UIPart } from '@/types/streaming';

interface AccumulatorState {
    message: ChatMessage;
    lastSeq: number;
    pendingDeltas: MessageDelta[]; // For out-of-order handling
}

class DeltaAccumulatorClass {
    private accumulators = new Map<string, AccumulatorState>();

    /**
     * Initialize accumulator with a full message (from message_added)
     */
    initMessage(message: ChatMessage): void {
        console.log(`[DELTA_ACC_DEBUG] initMessage called, id=${message.id}, existingKeys=${Array.from(this.accumulators.keys()).join(',')}`);
        this.accumulators.set(message.id, {
            message: structuredClone(message),
            lastSeq: 0,
            pendingDeltas: [],
        });
        console.log(`[DELTA_ACC_DEBUG] initMessage done, accumulatorSize=${this.accumulators.size}`);
    }

    /**
     * Check if a message is being accumulated
     */
    hasMessage(messageId: string): boolean {
        return this.accumulators.has(messageId);
    }

    /**
     * Apply deltas to the accumulated message and return a cloned updated message.
     * Clone is necessary for React to detect state changes.
     */
    applyDeltas(payload: MessageDeltaPayload): ChatMessage | null {
        const { messageId, deltas } = payload;
        console.log(
            `[DELTA_ACC_DEBUG] applyDeltas called, messageId=${messageId}, deltasCount=${deltas.length}, existingKeys=${Array.from(this.accumulators.keys()).join(',')}`
        );
        const acc = this.accumulators.get(messageId);

        if (!acc) {
            // Message not initialized, can't apply deltas
            console.warn(
                `[DELTA_ACC_DEBUG] Message ${messageId} not found in accumulator, cannot apply deltas. Available keys: ${Array.from(this.accumulators.keys()).join(',')}`
            );
            return null;
        }

        // Sort deltas by sequence number
        const sorted = [...deltas].sort((a, b) => a.seq - b.seq);

        let hasChanges = false;
        let skippedCount = 0;
        let appliedCount = 0;
        for (const delta of sorted) {
            // Skip if already applied
            if (delta.seq <= acc.lastSeq) {
                skippedCount++;
                continue;
            }

            // Handle out-of-order deltas (gap detection)
            // But if lastSeq is 0, this is the first delta - accept any seq to sync with backend
            if (acc.lastSeq > 0 && delta.seq > acc.lastSeq + 1) {
                // Store for later processing
                console.log(`[DELTA_ACC_DEBUG] Out of order delta, seq=${delta.seq}, lastSeq=${acc.lastSeq}, storing for later`);
                acc.pendingDeltas.push(delta);
                continue;
            }

            this.applyDelta(acc.message, delta);
            acc.lastSeq = delta.seq;
            hasChanges = true;
            appliedCount++;

            // Process any pending deltas that are now in order
            this.processPendingDeltas(acc);
        }
        console.log(`[DELTA_ACC_DEBUG] applyDeltas result: hasChanges=${hasChanges}, applied=${appliedCount}, skipped=${skippedCount}, lastSeq=${acc.lastSeq}`);

        // Clone parts BEFORE returning to ensure React state doesn't share references with accumulator
        // This is critical: we modify acc.message in place, so we need to clone parts
        // and update acc.message.message.parts to point to the new array
        if (hasChanges) {
            // Deep clone parts to ensure nested objects (like tool input) are also cloned
            const deepClonePart = (part: UIPart): UIPart => {
                const cloned = { ...part } as Record<string, unknown>;
                // Deep clone input object for tool parts
                if ('input' in part && part.input && typeof part.input === 'object') {
                    cloned.input = { ...part.input };
                }
                // Deep clone output object for tool parts
                if ('output' in part && part.output && typeof part.output === 'object') {
                    cloned.output = Array.isArray(part.output) ? [...part.output] : { ...part.output };
                }
                return cloned as UIPart;
            };

            const clonedParts = (acc.message.message.parts || []).map(deepClonePart);
            // Update accumulator's parts to the cloned array so next delta doesn't affect returned message
            acc.message = {
                ...acc.message,
                message: {
                    ...acc.message.message,
                    parts: clonedParts,
                },
            };
            // Return another clone for React (so React state and accumulator don't share)
            return {
                ...acc.message,
                message: {
                    ...acc.message.message,
                    parts: clonedParts.map(deepClonePart),
                },
            };
        }

        return acc.message;
    }

    /**
     * Full sync for recovery - replaces accumulated state with full message
     */
    syncMessage(message: ChatMessage): void {
        const acc = this.accumulators.get(message.id);
        if (acc) {
            acc.message = structuredClone(message);
            acc.pendingDeltas = [];
            // Note: Don't reset lastSeq to prevent re-applying old deltas
        } else {
            this.initMessage(message);
        }
    }

    /**
     * Get the current accumulated message
     */
    getMessage(messageId: string): ChatMessage | null {
        return this.accumulators.get(messageId)?.message ?? null;
    }

    /**
     * Clean up accumulator for a completed message
     */
    cleanup(messageId: string): void {
        this.accumulators.delete(messageId);
    }

    /**
     * Apply a single delta to the message
     */
    private applyDelta(message: ChatMessage, delta: MessageDelta): void {
        const parts = (message.message.parts || []) as UIPart[];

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
                const part = parts[delta.partIndex] as Record<string, unknown>;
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
                message.metadata = { ...message.metadata, ...delta.metadata };
                break;
            }
        }

        message.message.parts = parts;
    }

    /**
     * Process pending out-of-order deltas
     */
    private processPendingDeltas(acc: AccumulatorState): void {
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
}

// Singleton instance
export const deltaAccumulator = new DeltaAccumulatorClass();
