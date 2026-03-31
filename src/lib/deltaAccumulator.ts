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
    // Buffer for streaming deltas that arrive before the tool part is added
    pendingStreamingDeltas: Map<string, { stdout: string; stderr: string }>;
}

class DeltaAccumulatorClass {
    private accumulators = new Map<string, AccumulatorState>();
    // Global buffer for streaming deltas that arrive before the message is initialized
    // Key: messageId, Value: Map<toolCallId, {stdout, stderr}>
    private earlyStreamingDeltas = new Map<string, Map<string, { stdout: string; stderr: string }>>();

    /**
     * Initialize accumulator with a full message (from message_added)
     */
    initMessage(message: ChatMessage): void {
        // Check for early streaming deltas
        const earlyDeltas = this.earlyStreamingDeltas.get(message.id);

        this.accumulators.set(message.id, {
            message: structuredClone(message),
            lastSeq: 0,
            pendingDeltas: [],
            pendingStreamingDeltas: earlyDeltas || new Map(),
        });

        // Clean up early deltas
        if (earlyDeltas) {
            this.earlyStreamingDeltas.delete(message.id);
        }
    }

    /**
     * Hydrate accumulators from persisted thread messages after a page reload or refetch.
     * Without this, subsequent message_delta events have no base message to apply onto.
     */
    hydrateMessages(messages: ChatMessage[]): void {
        for (const message of messages) {
            if (this.accumulators.has(message.id)) {
                this.syncMessage(message);
            } else {
                this.initMessage(message);
            }
        }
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
        const acc = this.accumulators.get(messageId);

        if (!acc) {
            // Message not initialized yet - buffer streaming deltas for later
            for (const delta of deltas) {
                if (delta.type === 'tool_output_streaming') {
                    let messageBuffer = this.earlyStreamingDeltas.get(messageId);
                    if (!messageBuffer) {
                        messageBuffer = new Map();
                        this.earlyStreamingDeltas.set(messageId, messageBuffer);
                    }
                    const pending = messageBuffer.get(delta.toolCallId) || { stdout: '', stderr: '' };
                    if (delta.stream.stdout) pending.stdout += delta.stream.stdout;
                    if (delta.stream.stderr) pending.stderr += delta.stream.stderr;
                    messageBuffer.set(delta.toolCallId, pending);
                }
            }
            return null;
        }

        // Sort deltas by sequence number
        const sorted = [...deltas].sort((a, b) => a.seq - b.seq);

        let hasChanges = false;
        for (const delta of sorted) {
            // Skip if already applied - but NOT for tool_output_streaming deltas
            // which use a separate sequence counter on the backend
            if (delta.seq <= acc.lastSeq && delta.type !== 'tool_output_streaming') {
                continue;
            }

            // Handle out-of-order deltas (gap detection)
            // But if lastSeq is 0, this is the first delta - accept any seq to sync with backend
            // Also skip this check for tool_output_streaming which has separate sequence counter
            if (acc.lastSeq > 0 && delta.seq > acc.lastSeq + 1 && delta.type !== 'tool_output_streaming') {
                // Store for later processing
                acc.pendingDeltas.push(delta);
                continue;
            }

            this.applyDelta(acc.message, delta);
            // Don't update lastSeq for streaming deltas - they have separate sequence counter
            if (delta.type !== 'tool_output_streaming') {
                acc.lastSeq = delta.seq;
            }
            hasChanges = true;

            // Process any pending deltas that are now in order
            this.processPendingDeltas(acc);
        }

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
                // Deep clone streamingOutput object for tool parts
                const partWithStreaming = part as { streamingOutput?: { stdout: string; stderr: string } };
                if ('streamingOutput' in part && partWithStreaming.streamingOutput && typeof partWithStreaming.streamingOutput === 'object') {
                    cloned.streamingOutput = { ...partWithStreaming.streamingOutput };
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
     * Full sync for recovery - replaces accumulated state with full message.
     *
     * IMPORTANT: During active streaming, the DB version (from message_updated) can be
     * stale because DB writes are throttled (~1s). If the accumulated text is ahead of
     * the sync message, we preserve accumulated text/reasoning parts and only merge
     * metadata + structural changes (new tool parts, tool state updates).
     * This prevents the "text disappears then reappears" bug.
     */
    syncMessage(message: ChatMessage): void {
        const acc = this.accumulators.get(message.id);
        if (acc) {
            const accTextLen = this.getTextContentLength(acc.message);
            const syncTextLen = this.getTextContentLength(message);
            const accPartsCount = (acc.message.message.parts || []).length;
            const syncPartsCount = (message.message.parts || []).length;

            // During active streaming (lastSeq > 0), the accumulated state may be ahead of
            // the throttled DB snapshot. Preserve accumulated state if it has more text content
            // or more parts (e.g., tool parts added via deltas but not yet written to DB).
            if (acc.lastSeq > 0 && (accTextLen > syncTextLen || accPartsCount > syncPartsCount)) {
                // Accumulated state is ahead — don't overwrite text content.
                // Merge metadata and structural changes only.
                acc.message = {
                    ...acc.message,
                    metadata: { ...acc.message.metadata, ...message.metadata },
                };

                // Merge new parts that don't exist in accumulated state (e.g., tool parts added server-side)
                const accParts = (acc.message.message.parts || []) as UIPart[];
                const syncParts = (message.message.parts || []) as UIPart[];
                if (syncParts.length > accParts.length) {
                    // The sync message has more parts — append the new ones
                    const newParts = syncParts.slice(accParts.length);
                    acc.message.message.parts = [...accParts, ...newParts.map(p => structuredClone(p))];
                }

                // Update tool part states from sync message (output-available, output-error, etc.)
                for (const syncPart of syncParts) {
                    const sp = syncPart as { toolCallId?: string; state?: string; output?: unknown; errorText?: string };
                    if (!sp.toolCallId) continue;
                    const accPart = accParts.find(
                        (p: UIPart) => (p as { toolCallId?: string }).toolCallId === sp.toolCallId
                    ) as { state?: string; output?: unknown; errorText?: string } | undefined;
                    if (accPart && sp.state && sp.state !== accPart.state) {
                        accPart.state = sp.state;
                        if (sp.output !== undefined) accPart.output = sp.output;
                        if (sp.errorText !== undefined) accPart.errorText = sp.errorText;
                    }
                }
            } else {
                acc.message = structuredClone(message);
            }
            acc.pendingDeltas = [];
            // Note: Don't reset lastSeq to prevent re-applying old deltas
        } else {
            this.initMessage(message);
        }
    }

    /**
     * Calculate total text content length for text and reasoning parts
     */
    private getTextContentLength(message: ChatMessage): number {
        return (message.message.parts || [])
            .filter((p: UIPart) => {
                const type = (p as { type?: string }).type;
                return type === 'text' || type === 'reasoning';
            })
            .reduce((sum: number, p: UIPart) => sum + ((p as { text?: string }).text || '').length, 0);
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
                const newPart = structuredClone(delta.part);
                parts.push(newPart);
                // Check if there are buffered streaming deltas for this tool part
                if ('toolCallId' in newPart && typeof newPart.toolCallId === 'string') {
                    const acc = this.accumulators.get(message.id);
                    const pendingStreaming = acc?.pendingStreamingDeltas.get(newPart.toolCallId);
                    if (pendingStreaming && (pendingStreaming.stdout || pendingStreaming.stderr)) {
                        // Apply buffered streaming output to the new part
                        (newPart as { streamingOutput?: { stdout: string; stderr: string } }).streamingOutput = {
                            stdout: pendingStreaming.stdout,
                            stderr: pendingStreaming.stderr,
                        };
                        acc?.pendingStreamingDeltas.delete(newPart.toolCallId);
                    }
                }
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

            case 'tool_output_streaming': {
                // Find the part - try by partIndex first, then by toolCallId
                let partIndex = delta.partIndex;
                if (partIndex === -1 && delta.toolCallId) {
                    // Find part by toolCallId
                    partIndex = parts.findIndex(
                        (p: UIPart) => p && typeof p === 'object' && 'toolCallId' in p && (p as { toolCallId: string }).toolCallId === delta.toolCallId
                    );
                }

                if (partIndex === -1) {
                    // Part not found yet, buffer the streaming output
                    const acc = this.accumulators.get(message.id);
                    if (acc) {
                        const pending = acc.pendingStreamingDeltas.get(delta.toolCallId) || { stdout: '', stderr: '' };
                        if (delta.stream.stdout) pending.stdout += delta.stream.stdout;
                        if (delta.stream.stderr) pending.stderr += delta.stream.stderr;
                        acc.pendingStreamingDeltas.set(delta.toolCallId, pending);
                    }
                    break;
                }

                const part = parts[partIndex] as {
                    type: string;
                    streamingOutput?: { stdout: string; stderr: string };
                };
                if (part && part.type?.startsWith('tool-')) {
                    // Initialize streaming output if not present
                    if (!part.streamingOutput) {
                        part.streamingOutput = { stdout: '', stderr: '' };
                    }
                    // Append streaming output
                    if (delta.stream.stdout) {
                        part.streamingOutput.stdout += delta.stream.stdout;
                    }
                    if (delta.stream.stderr) {
                        part.streamingOutput.stderr += delta.stream.stderr;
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
