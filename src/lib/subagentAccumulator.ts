/**
 * SubagentAccumulator handles incremental subagent message updates from the WebSocket.
 *
 * Entries are keyed by RUN — the subagentMessageId (`subagent-<taskId>-<ts>`),
 * not the taskId. A resumed agent (`Task resume: <id>`) keeps its taskId but
 * starts a new run under a new Task tool call; keying by taskId made the new
 * run overwrite the old one, so the finished first card re-rendered the live
 * second run ("both subagents streaming at once, same transcript").
 */

import type { UIMessage } from 'ai';
import type { MessageDelta, SubagentMessage, SubagentStreamPayload, SubagentMessageAddedPayload, SubagentStreamContext, UIPart } from '@/types/streaming';
import { appendStreamTail } from './deltaAccumulator';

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
    /**
     * True while this entry was created from a delta whose base we never saw
     * (page reload / HMR / second window mid-stream). Deltas are buffered, not
     * applied: the server's seq numbering is relative to the FULL transcript,
     * so applying `text_append`/`tool_input_append` at their partIndex onto an
     * empty parts array silently drops text and mislabels tool parts — the
     * "card empties on refresh, then re-fills with nameless tools" bug. The
     * entry becomes live once a server snapshot (message + lastSeq) lands.
     */
    hydrating: boolean;
}

/** One in-flight subagent transcript as served by `GET /threads/:id/subagents/live`. */
export interface LiveSubagentSnapshot {
    context: SubagentStreamContext;
    lastSeq: number;
    message: UIMessage;
}

export type LiveSubagentSnapshotLoader = (threadId: string) => Promise<LiveSubagentSnapshot[]>;

const HYDRATION_RETRY_MS = 1000;

class SubagentAccumulatorClass {
    private accumulators = new Map<string, SubagentAccumulatorState>();

    // Callback for notifying React of state changes
    private onChange?: (runKey: string, message: SubagentMessage, threadId: string) => void;
    // Further listeners: every mounted conversation pane (the routed one and a
    // split pane) subscribes here and filters by its own thread.
    private changeListeners = new Set<(runKey: string, message: SubagentMessage, threadId: string) => void>();

    private snapshotLoader?: LiveSubagentSnapshotLoader;
    private hydrationInFlight = new Map<string, Promise<void>>();
    private hydrationLastFailedAt = new Map<string, number>();

    /**
     * Set the callback for when a subagent message changes
     */
    setOnChange(callback: ((runKey: string, message: SubagentMessage, threadId: string) => void) | undefined): void {
        this.onChange = callback;
    }

    /** Subscribe to subagent changes; returns the unsubscribe. */
    addChangeListener(listener: (runKey: string, message: SubagentMessage, threadId: string) => void): () => void {
        this.changeListeners.add(listener);
        return () => {
            this.changeListeners.delete(listener);
        };
    }

    /**
     * Provide the fetcher for live snapshots (injected so the accumulator
     * stays free of transport concerns and testable without a server).
     */
    setSnapshotLoader(loader: LiveSubagentSnapshotLoader | undefined): void {
        this.snapshotLoader = loader;
    }

    /**
     * Initialize accumulator with a full message (from subagent_message_added)
     */
    initMessage(payload: SubagentMessageAddedPayload): void {
        const { context, message } = payload;

        this.accumulators.set(context.subagentMessageId, {
            taskId: context.taskId,
            threadId: context.threadId,
            // The server's message carries an empty id; the run id is what
            // keys the run everywhere downstream (subagentRunKey).
            message: { ...structuredClone(message), id: context.subagentMessageId },
            parentMessageId: context.parentMessageId,
            parentToolCallId: context.parentToolCallId,
            subagentMessageId: context.subagentMessageId,
            lastSeq: 0,
            pendingDeltas: [],
            isStreaming: true,
            hydrating: false,
        });

        this.notifyChange(context.subagentMessageId);
    }

    /**
     * Check if a subagent run is being tracked
     */
    hasSubagent(runKey: string): boolean {
        return this.accumulators.has(runKey);
    }

    /**
     * Apply deltas to the accumulated subagent message
     */
    applyDeltas(payload: SubagentStreamPayload): void {
        const { context, deltas } = payload;
        let acc = this.accumulators.get(context.subagentMessageId);

        // No base for these deltas (page refresh mid-stream): park them and
        // ask the server for the transcript they apply to. See `hydrating`.
        if (!acc) {
            console.log(`[SubagentAccumulator] Task ${context.taskId} not found, hydrating from live snapshot`);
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
                hydrating: true,
            };
            this.accumulators.set(context.subagentMessageId, newAcc);
            acc = newAcc;
        }

        if (acc.hydrating) {
            acc.pendingDeltas.push(...deltas);
            this.requestHydration(context.threadId);
            return;
        }

        // Sort deltas by sequence number
        const sorted = [...deltas].sort((a, b) => a.seq - b.seq);

        let hasChanges = false;
        for (const delta of sorted) {
            // Live Bash stdout/stderr and Bash part-state updates ride the Bash
            // stream's own counter, not the transcript's — never gate or advance
            // on them. They address a part by toolCallId, not by index.
            if (delta.type === 'tool_output_streaming' || (delta.type === 'part_update' && delta.partIndex === -1 && delta.toolCallId)) {
                this.applyDelta(acc.message, delta);
                hasChanges = true;
                continue;
            }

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
            this.notifyChange(context.subagentMessageId);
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
        const acc = this.accumulators.get(context.subagentMessageId);
        if (acc) {
            const hasFinal = !!finalMessage && Array.isArray(finalMessage.parts) && finalMessage.parts.length > 0;
            if (hasFinal) {
                acc.message = { ...finalMessage, id: acc.message.id };
            } else if (acc.hydrating) {
                // Parked with no transcript and none coming: publishing empty
                // parts would blank the persisted card. The DB row is the record.
                this.accumulators.delete(context.subagentMessageId);
                return;
            }
            // The final message supersedes any snapshot still in flight.
            acc.hydrating = false;
            acc.pendingDeltas = [];
            acc.isStreaming = false;
            this.notifyChange(context.subagentMessageId);
        }
    }

    /**
     * Fetch the server's live transcripts for a thread and unpark every
     * hydrating entry they cover. One request per thread at a time; a failed
     * request is retried on the next delta after HYDRATION_RETRY_MS.
     */
    private requestHydration(threadId: string): void {
        if (!this.snapshotLoader || this.hydrationInFlight.has(threadId)) return;
        const failedAt = this.hydrationLastFailedAt.get(threadId);
        if (failedAt !== undefined && Date.now() - failedAt < HYDRATION_RETRY_MS) return;

        const loader = this.snapshotLoader;
        const run = loader(threadId)
            .then(snapshots => {
                this.hydrationLastFailedAt.delete(threadId);
                for (const snapshot of snapshots) {
                    this.applyLiveSnapshot(snapshot);
                }
            })
            .catch(error => {
                console.error('[SubagentAccumulator] Live snapshot fetch failed:', error);
                this.hydrationLastFailedAt.set(threadId, Date.now());
            })
            .finally(() => {
                this.hydrationInFlight.delete(threadId);
            });
        this.hydrationInFlight.set(threadId, run);
    }

    /**
     * Seed a hydrating entry with the server's transcript and replay the
     * deltas parked since, dropping the ones the snapshot already contains.
     * Exposed for tests; production goes through requestHydration.
     */
    applyLiveSnapshot(snapshot: LiveSubagentSnapshot): void {
        const { context } = snapshot;
        const acc = this.accumulators.get(context.subagentMessageId);
        // Only a still-parked entry takes a snapshot: a completed subagent
        // already holds its final message, and a live one would be rewound.
        if (!acc || !acc.hydrating) return;

        acc.message = this.cloneMessage({ ...snapshot.message, id: acc.subagentMessageId });
        acc.lastSeq = snapshot.lastSeq;
        acc.parentMessageId = context.parentMessageId || acc.parentMessageId;
        acc.parentToolCallId = context.parentToolCallId ?? acc.parentToolCallId;
        acc.hydrating = false;

        const parked = acc.pendingDeltas.filter(d => d.seq > acc.lastSeq);
        acc.pendingDeltas = [];
        parked.sort((a, b) => a.seq - b.seq);
        for (const delta of parked) {
            if (delta.seq <= acc.lastSeq) continue;
            if (delta.seq > acc.lastSeq + 1) {
                acc.pendingDeltas.push(delta);
                continue;
            }
            this.applyDelta(acc.message, delta);
            acc.lastSeq = delta.seq;
            this.processPendingDeltas(acc);
        }

        acc.message = this.cloneMessage(acc.message);
        this.notifyChange(context.subagentMessageId);
    }

    /**
     * Register an in-flight subagent the renderer never saw start (thread
     * entered or reloaded while a background agent was already running).
     * The server's live snapshot is the transcript AND the seq base, so later
     * deltas apply directly instead of parking for hydration. An entry that
     * already exists — started here, or already completed — is left alone.
     */
    seedLive(snapshot: LiveSubagentSnapshot): void {
        const { context } = snapshot;
        if (this.accumulators.has(context.subagentMessageId)) return;
        this.accumulators.set(context.subagentMessageId, {
            taskId: context.taskId,
            threadId: context.threadId,
            message: this.cloneMessage({ ...snapshot.message, id: context.subagentMessageId }),
            parentMessageId: context.parentMessageId,
            parentToolCallId: context.parentToolCallId,
            subagentMessageId: context.subagentMessageId,
            lastSeq: snapshot.lastSeq,
            pendingDeltas: [],
            isStreaming: true,
            hydrating: false,
        });
        this.notifyChange(context.subagentMessageId);
    }

    /** Whether a tracked subagent is still waiting for its live snapshot. */
    isHydrating(runKey: string): boolean {
        return this.accumulators.get(runKey)?.hydrating ?? false;
    }

    /**
     * Get all subagent messages for a parent message ID
     */
    getSubagentsByParent(parentMessageId: string): SubagentMessage[] {
        const results: SubagentMessage[] = [];
        for (const acc of this.accumulators.values()) {
            if (acc.parentMessageId === parentMessageId && !acc.hydrating) {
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
     * Get a subagent run by its subagentMessageId
     */
    getSubagent(runKey: string): SubagentMessage | null {
        const acc = this.accumulators.get(runKey);
        // A hydrating entry has no renderable transcript yet — handing out its
        // empty parts is exactly what wiped the persisted card on reload.
        if (!acc || acc.hydrating) return null;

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
            if (acc.threadId === threadId && acc.isStreaming && !acc.hydrating) {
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
    cleanup(runKey: string): void {
        this.accumulators.delete(runKey);
    }

    /**
     * Clean up all subagents for a thread
     */
    cleanupByThread(threadId: string): void {
        for (const [runKey, acc] of this.accumulators.entries()) {
            // Once the generation is over the server has purged its live
            // transcripts, so a still-parked entry can never be hydrated.
            if (acc.threadId === threadId && (!acc.isStreaming || acc.hydrating)) {
                this.accumulators.delete(runKey);
            }
        }
        this.hydrationLastFailedAt.delete(threadId);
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
            if ('streamingOutput' in part && part.streamingOutput && typeof part.streamingOutput === 'object') {
                cloned.streamingOutput = { ...(part.streamingOutput as object) };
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

            case 'tool_output_streaming': {
                // Rolling tail of live stdout/stderr on the Bash part, resolved by
                // toolCallId (the server sends partIndex -1). Mirrors the parent
                // accumulator; the final output replaces it on tool_output_set.
                let partIndex = delta.partIndex;
                if (partIndex === -1 && delta.toolCallId) {
                    partIndex = parts.findIndex(
                        (p: UIPart) => p && typeof p === 'object' && 'toolCallId' in p && (p as { toolCallId: string }).toolCallId === delta.toolCallId
                    );
                }
                const part = partIndex === -1 ? undefined : (parts[partIndex] as { type: string; streamingOutput?: { stdout: string; stderr: string } });
                if (part && part.type?.startsWith('tool-')) {
                    if (!part.streamingOutput) {
                        part.streamingOutput = { stdout: '', stderr: '' };
                    }
                    if (delta.stream.stdout) {
                        part.streamingOutput.stdout = appendStreamTail(part.streamingOutput.stdout, delta.stream.stdout);
                    }
                    if (delta.stream.stderr) {
                        part.streamingOutput.stderr = appendStreamTail(part.streamingOutput.stderr, delta.stream.stderr);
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

    private notifyChange(runKey: string): void {
        if (!this.onChange && this.changeListeners.size === 0) return;
        const subagent = this.getSubagent(runKey);
        const threadId = this.accumulators.get(runKey)?.threadId;
        if (!subagent || !threadId) return;
        this.onChange?.(runKey, subagent, threadId);
        for (const listener of this.changeListeners) {
            listener(runKey, subagent, threadId);
        }
    }
}

// Singleton instance
export const subagentAccumulator = new SubagentAccumulatorClass();
