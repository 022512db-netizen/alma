/**
 * Alma WebSocket Client — matches real Alma server protocol
 *
 * Server sends:
 *   - message_delta: { messageId, threadId, deltas: MessageDelta[] }
 *   - message_added: { id, message: UIMessage, ... }
 *   - thread_generating: { id: threadId, isGenerating: boolean, model?: string }
 *   - generation_error: { threadId, error: string }
 *   - memory_retrieval_progress: { threadId, stage, message, retrievedMemories? }
 *   - skill_analysis_progress: { threadId, stage, message, selectedSkills? }
 *   - tool_analysis_progress: { threadId, stage, message }
 *
 * Client sends:
 *   - generate_response: { threadId, model?, userMessage: { role, parts } }
 *   - stop_generation: { threadId }
 */
import { EventEmitter } from 'events';
import { api } from './client.js';

// ── Bun-compatible WebSocket layer ──
// Bun has a bug (https://github.com/oven-sh/bun/issues/5951) where the `ws`
// npm package fails because `http.request()` fires "response" instead of
// "upgrade" for 101 status codes.  Bun ships a working native WebSocket, so
// we use that when running under Bun, wrapped in a thin adapter that exposes
// the same `.on()` / `.send()` / `.close()` / `.readyState` interface that
// the rest of this file expects (matching the `ws` npm package API).

const isBun = typeof globalThis.Bun !== 'undefined';

/** Minimal interface matching what this file needs from both `ws` and native WebSocket. */
interface WsLike {
    readyState: number;
    send(data: string): void;
    close(): void;
    on(event: string, listener: (...args: unknown[]) => void): void;
}

/** readyState constant — identical across `ws` and native WebSocket (1 = OPEN). */
const _WS_OPEN = 1; // eslint-disable-line @typescript-eslint/no-unused-vars

/**
 * Wrap a native browser-style WebSocket so it behaves like the `ws` package:
 *   - `.on("open", cb)`      → `ws.onopen`
 *   - `.on("message", cb)`   → `ws.onmessage`, unwrapping `event.data`
 *   - `.on("close", cb)`     → `ws.onclose`
 *   - `.on("error", cb)`     → `ws.onerror`
 */
function wrapNativeWs(url: string): WsLike {
    const native = new WebSocket(url);
    const emitter = new EventEmitter();

    native.onopen = () => emitter.emit('open');
    native.onmessage = (event: MessageEvent) => emitter.emit('message', event.data);
    native.onclose = () => emitter.emit('close');
    native.onerror = (err: Event) => emitter.emit('error', err);

    return {
        get readyState() {
            return native.readyState;
        },
        send: (data: string) => native.send(data),
        close: () => native.close(),
        on: (event: string, listener: (...args: unknown[]) => void) => {
            emitter.on(event, listener);
        },
    };
}

/** Create a WsLike instance using native WebSocket (Bun) or the `ws` package (Node). */
async function createWs(url: string): Promise<WsLike> {
    if (isBun) {
        return wrapNativeWs(url);
    }
    // Lazy-import `ws` only under Node so Bun never loads it.
    const { default: NodeWebSocket } = await import('ws');
    return new NodeWebSocket(url) as unknown as WsLike;
}

// ── Delta types (matching Alma's streaming.ts) ──

interface BaseDelta {
    type: string;
    messageId: string;
    threadId: string;
    seq: number;
}

interface TextAppendDelta extends BaseDelta {
    type: 'text_append';
    partIndex: number;
    partType: 'text' | 'reasoning';
    text: string;
}

interface PartAddDelta extends BaseDelta {
    type: 'part_add';
    part: {
        type: string;
        toolName?: string;
        toolCallId?: string;
        args?: Record<string, unknown>;
        [key: string]: unknown;
    };
}

interface PartUpdateDelta extends BaseDelta {
    type: 'part_update';
    partIndex: number;
    toolCallId?: string;
    updates: Record<string, unknown>;
}

interface ToolOutputSetDelta extends BaseDelta {
    type: 'tool_output_set';
    partIndex: number;
    output: unknown;
    state: string;
    errorText?: string;
}

interface ToolOutputStreamingDelta extends BaseDelta {
    type: 'tool_output_streaming';
    partIndex: number;
    toolCallId: string;
    stream: { stdout?: string; stderr?: string };
}

interface ToolInputAppendDelta extends BaseDelta {
    type: 'tool_input_append';
    partIndex: number;
    inputKey: string;
    text: string;
}

type MessageDelta =
    | TextAppendDelta
    | PartAddDelta
    | PartUpdateDelta
    | ToolOutputSetDelta
    | ToolOutputStreamingDelta
    | ToolInputAppendDelta
    | (BaseDelta & Record<string, unknown>);

// ── Stream event types emitted to the TUI ──

export type StreamEventType =
    | 'connected'
    | 'text_delta'
    | 'reasoning_delta'
    | 'tool_start'
    | 'tool_output'
    | 'tool_streaming'
    | 'tool_update'
    | 'tool_input_append'
    | 'progress'
    | 'generating'
    | 'done'
    | 'error'
    | 'message_added'
    | 'subagent_added'
    | 'subagent_delta'
    | 'subagent_completed'
    | 'disconnected';

export interface StreamEvent {
    type: StreamEventType;
    data?: unknown;
}

/** Progress event data — for memory retrieval, skill analysis, etc. */
export interface ProgressData {
    category: 'memory' | 'skill' | 'tool_analysis';
    stage: string;
    message: string;
    retrievedMemories?: unknown[];
    selectedSkills?: unknown[];
}

// ── WebSocket client ──

export class AlmaWebSocket extends EventEmitter {
    private ws: WsLike | null = null;
    private activeThreadId: string | null = null;
    private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    private intentionalClose = false;
    /** Mirror of server-side parts array for partIndex → toolCallId resolution */
    private serverParts: Array<{ type: string; toolCallId?: string }> = [];

    connect(): void {
        if (this.ws) return;
        const url = api.getWsUrl();
        this.intentionalClose = false;

        createWs(url)
            .then(ws => {
                // Guard against connect() being called again, or disconnect() while awaiting.
                if (this.intentionalClose) {
                    ws.close();
                    return;
                }
                if (this.ws) {
                    ws.close();
                    return;
                }
                this.ws = ws;

                ws.on('open', () => {
                    this.emit('stream', { type: 'connected' } as StreamEvent);
                });

                ws.on('message', (raw: unknown) => {
                    try {
                        // `ws` package delivers Buffer; native WebSocket delivers a string.
                        const text = typeof raw === 'string' ? raw : String(raw);
                        const msg = JSON.parse(text);
                        this.handleMessage(msg);
                    } catch {
                        // ignore parse errors
                    }
                });

                ws.on('close', () => {
                    this.ws = null;
                    this.emit('stream', { type: 'disconnected' } as StreamEvent);
                    if (!this.intentionalClose) {
                        this.reconnectTimer = setTimeout(() => this.connect(), 500);
                    }
                });

                ws.on('error', () => {
                    // handled in close
                });
            })
            .catch(() => {
                // Failed to create WebSocket — schedule reconnect
                if (!this.intentionalClose) {
                    this.reconnectTimer = setTimeout(() => this.connect(), 500);
                }
            });
    }

    disconnect(): void {
        this.intentionalClose = true;
        if (this.reconnectTimer) {
            clearTimeout(this.reconnectTimer);
            this.reconnectTimer = null;
        }
        if (this.ws) {
            this.ws.close();
            this.ws = null;
        }
    }

    /**
     * Send a user message to generate a response.
     * Format matches Alma's chatApiClient.generateResponse()
     *
     * @param images  Optional array of attached images (base64-encoded PNG data)
     */
    sendMessage(threadId: string, text: string, model?: string, images?: Array<{ data: string; mediaType: string; filename?: string }>): void {
        if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return;
        this.activeThreadId = threadId;

        // Build parts: text first (if non-empty), then images — matching GUI format.
        // Empty text parts cause "text content blocks must be non-empty" from AI providers.
        const parts: Array<Record<string, unknown>> = [];
        if (text.trim()) {
            parts.push({ type: 'text', text });
        }
        if (images) {
            for (const img of images) {
                parts.push({
                    type: 'file',
                    mediaType: img.mediaType,
                    url: `data:${img.mediaType};base64,${img.data}`,
                    filename: img.filename || 'clipboard.png',
                });
            }
        }

        try {
            this.ws.send(
                JSON.stringify({
                    type: 'generate_response',
                    data: {
                        threadId,
                        model: model || undefined,
                        userMessage: {
                            role: 'user',
                            parts,
                        },
                    },
                })
            );
        } catch (err) {
            // JSON serialization or send failure (e.g. message too large)
            this.emit('stream', {
                type: 'error',
                data: { error: `Failed to send message: ${err instanceof Error ? err.message : String(err)}` },
            } as StreamEvent);
        }
    }

    cancelGeneration(threadId: string): void {
        if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return;
        this.ws.send(
            JSON.stringify({
                type: 'stop_generation',
                data: { threadId },
            })
        );
    }

    /** Set the active thread for event filtering. Events from other threads are ignored. */
    setActiveThread(threadId: string | null): void {
        this.activeThreadId = threadId;
    }

    isConnected(): boolean {
        return this.ws !== null && this.ws.readyState === WebSocket.OPEN;
    }

    // ── Handle incoming messages ──

    /** Check if an event belongs to the active thread. Reject if no active thread or mismatch. */
    private isActiveThread(threadId: string | undefined): boolean {
        if (!this.activeThreadId) return false;
        if (!threadId) return false;
        return threadId === this.activeThreadId;
    }

    private handleMessage(msg: { type: string; data?: Record<string, unknown> }): void {
        const { type, data } = msg;
        if (!data) return;

        switch (type) {
            // Server-level error (e.g. generateChatResponse threw before thread_generating was sent)
            case 'error': {
                this.emit('stream', {
                    type: 'error',
                    data: { error: (data.error as string) || 'Unknown server error' },
                } as StreamEvent);
                break;
            }

            case 'message_delta':
                this.handleMessageDelta(data);
                break;

            case 'thread_generating': {
                // thread_generating uses `data.id` not `data.threadId`
                if (!this.isActiveThread(data.id as string)) return;
                const isGenerating = data.isGenerating as boolean;

                // Reset server parts tracking for new generation
                if (isGenerating) {
                    this.serverParts = [];
                }

                this.emit('stream', {
                    type: 'generating',
                    data: { isGenerating, model: data.model },
                } as StreamEvent);

                if (!isGenerating) {
                    this.emit('stream', { type: 'done' } as StreamEvent);
                }
                break;
            }

            case 'generation_error': {
                if (!this.isActiveThread(data.threadId as string)) return;
                this.emit('stream', {
                    type: 'error',
                    data: { error: data.error || 'Unknown error' },
                } as StreamEvent);
                break;
            }

            case 'message_added': {
                // Strict filtering: extract threadId from multiple possible locations
                const addedThreadId = (data.threadId ||
                    // eslint-disable-next-line @typescript-eslint/no-explicit-any
                    (data as any).message?.threadId ||
                    (typeof data.id === 'string' ? (data.id as string).split('--')[0] : undefined)) as string | undefined;
                // Reject if we can't determine threadId or it doesn't match
                if (!addedThreadId || !this.isActiveThread(addedThreadId)) return;
                this.emit('stream', {
                    type: 'message_added',
                    data,
                } as StreamEvent);
                // The streaming assistant message is added with the parts it
                // already has (often the first text chunk); later ones come as
                // message_delta and index into these.
                const added = data.message as { role?: string; parts?: PartAddDelta['part'][] } | undefined;
                if (added?.role === 'assistant' && !data.parentToolCallId && this.serverParts.length === 0 && Array.isArray(added.parts)) {
                    for (const part of added.parts) this.addServerPart(part);
                }
                break;
            }

            // -- Progress events --
            case 'memory_retrieval_progress': {
                if (!this.isActiveThread(data.threadId as string)) return;
                this.emit('stream', {
                    type: 'progress',
                    data: {
                        category: 'memory',
                        stage: data.stage,
                        message: data.message,
                        retrievedMemories: data.retrievedMemories,
                    } as ProgressData,
                } as StreamEvent);
                break;
            }

            case 'skill_analysis_progress': {
                if (!this.isActiveThread(data.threadId as string)) return;
                this.emit('stream', {
                    type: 'progress',
                    data: {
                        category: 'skill',
                        stage: data.stage,
                        message: data.message,
                        selectedSkills: data.selectedSkills,
                    } as ProgressData,
                } as StreamEvent);
                break;
            }

            case 'tool_analysis_progress': {
                if (!this.isActiveThread(data.threadId as string)) return;
                this.emit('stream', {
                    type: 'progress',
                    data: {
                        category: 'tool_analysis',
                        stage: data.stage,
                        message: data.message,
                    } as ProgressData,
                } as StreamEvent);
                break;
            }

            case 'subagent_message_added':
            case 'subagent_message_delta':
            case 'subagent_message_completed': {
                const context = data.context as Record<string, unknown> | undefined;
                if (!context || !this.isActiveThread(context.threadId as string)) return;
                const eventType =
                    type === 'subagent_message_added' ? 'subagent_added' : type === 'subagent_message_delta' ? 'subagent_delta' : 'subagent_completed';
                this.emit('stream', { type: eventType, data } as StreamEvent);
                break;
            }

            default:
                break;
        }
    }

    /** A part the server added to the streaming assistant message (from part_add or message_added). */
    private addServerPart(part: PartAddDelta['part']): void {
        // Track every part in serverParts for partIndex resolution
        const toolCallId = part.toolCallId || (part.type.startsWith('tool') ? `tool-${Date.now()}-${this.serverParts.length}` : undefined);
        this.serverParts.push({ type: part.type, toolCallId });
        // A new text/reasoning part arrives with its first chunk already in
        // it; later chunks come as text_append.
        if ((part.type === 'text' || part.type === 'reasoning') && typeof part.text === 'string' && part.text) {
            this.emit('stream', { type: part.type === 'reasoning' ? 'reasoning_delta' : 'text_delta', data: part.text } as StreamEvent);
        }
        // Tool invocations — the type may be 'tool-invocation' or
        // something like 'tool-plugin--nowledge-mem--nowledge_mem_query'
        if (part.type.startsWith('tool')) {
            this.emit('stream', {
                type: 'tool_start',
                data: {
                    toolName: part.toolName || part.type.replace(/^tool-/, ''),
                    toolCallId: toolCallId!,
                    args: part.args,
                },
            } as StreamEvent);
        }
    }

    private handleMessageDelta(data: Record<string, unknown>): void {
        if (!this.isActiveThread(data.threadId as string)) return;

        const deltas = data.deltas as MessageDelta[];
        if (!Array.isArray(deltas)) return;

        for (const delta of deltas) {
            switch (delta.type) {
                case 'text_append': {
                    const d = delta as TextAppendDelta;
                    // Ensure serverParts tracks text parts at their index
                    while (this.serverParts.length <= d.partIndex) {
                        this.serverParts.push({ type: 'text' });
                    }
                    if (d.partType === 'reasoning') {
                        this.emit('stream', {
                            type: 'reasoning_delta',
                            data: d.text,
                        } as StreamEvent);
                    } else {
                        this.emit('stream', {
                            type: 'text_delta',
                            data: d.text,
                        } as StreamEvent);
                    }
                    break;
                }

                case 'part_add':
                    this.addServerPart((delta as PartAddDelta).part);
                    break;

                case 'tool_output_set': {
                    const d = delta as ToolOutputSetDelta;
                    // Resolve toolCallId from tracked serverParts
                    const resolvedToolCallId = this.serverParts[d.partIndex]?.toolCallId;
                    this.emit('stream', {
                        type: 'tool_output',
                        data: {
                            partIndex: d.partIndex,
                            toolCallId: resolvedToolCallId,
                            state: d.state,
                            output: d.output,
                            errorText: d.errorText,
                        },
                    } as StreamEvent);
                    break;
                }

                case 'tool_output_streaming': {
                    const d = delta as ToolOutputStreamingDelta;
                    this.emit('stream', {
                        type: 'tool_streaming',
                        data: {
                            toolCallId: d.toolCallId,
                            stream: d.stream,
                        },
                    } as StreamEvent);
                    break;
                }

                case 'part_update': {
                    const d = delta as PartUpdateDelta;
                    this.emit('stream', {
                        type: 'tool_update',
                        data: {
                            partIndex: d.partIndex,
                            toolCallId: d.toolCallId,
                            updates: d.updates,
                        },
                    } as StreamEvent);
                    break;
                }

                case 'tool_input_append': {
                    const d = delta as ToolInputAppendDelta;
                    // Resolve toolCallId from tracked serverParts
                    const inputToolCallId = this.serverParts[d.partIndex]?.toolCallId;
                    this.emit('stream', {
                        type: 'tool_input_append',
                        data: {
                            partIndex: d.partIndex,
                            toolCallId: inputToolCallId,
                            inputKey: d.inputKey,
                            text: d.text,
                        },
                    } as StreamEvent);
                    break;
                }

                default:
                    break;
            }
        }
    }
}
