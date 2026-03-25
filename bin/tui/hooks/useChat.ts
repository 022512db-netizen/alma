/**
 * useChat -- Hook for chat messaging and streaming
 *
 * Messages use an ordered `parts` array (text and tool parts interleaved)
 * to preserve the actual streaming sequence.
 */
import { useState, useCallback, useRef, useEffect } from 'react';
import { writeFileSync, readFileSync, mkdirSync } from 'fs';
import { join } from 'path';
import { homedir } from 'os';
import { AlmaWebSocket, type StreamEvent, type ProgressData } from '../api/websocket.js';
import { api } from '../api/client.js';
import type { ChatMessage, MessagePart } from '../components/MessageBubble.js';
import type { ToolCallData } from '../components/ToolCall.js';

const HISTORY_FILE = join(homedir(), '.config', 'alma', 'input-history.txt');
const MAX_HISTORY = 100;

function appendInputHistory(text: string) {
    try {
        mkdirSync(join(homedir(), '.config', 'alma'), { recursive: true });
        let lines: string[] = [];
        try {
            lines = readFileSync(HISTORY_FILE, 'utf-8').split('\n').filter(Boolean);
        } catch {
            /* file doesn't exist yet */
        }
        // Deduplicate consecutive: skip if same as last entry
        if (lines.length > 0 && lines[lines.length - 1] === text) return;
        lines.push(text);
        // Trim to max entries
        if (lines.length > MAX_HISTORY) lines = lines.slice(lines.length - MAX_HISTORY);
        writeFileSync(HISTORY_FILE, lines.join('\n') + '\n', 'utf-8');
    } catch {
        /* ignore */
    }
}

function loadInputHistory(): string[] {
    try {
        return readFileSync(HISTORY_FILE, 'utf-8').split('\n').filter(Boolean);
    } catch {
        return [];
    }
}

let msgIdCounter = 0;
function nextMsgId(): string {
    return `msg-${Date.now()}-${++msgIdCounter}`;
}

export interface ProgressStatus {
    memory?: { stage: string; message: string; count?: number };
    skill?: { stage: string; message: string; count?: number };
    toolAnalysis?: { stage: string; message: string };
}

interface PendingMessage {
    text: string;
}

// -- Helpers to update the parts array immutably --

/** Append text to the last text part, or create a new text part if needed. */
function appendText(parts: MessagePart[], delta: string): MessagePart[] {
    const result = [...parts];
    const last = result[result.length - 1];
    if (last && last.type === 'text') {
        result[result.length - 1] = { type: 'text', text: last.text + delta };
    } else {
        result.push({ type: 'text', text: delta });
    }
    return result;
}

/** Push a new tool part. */
function addToolPart(parts: MessagePart[], tool: ToolCallData): MessagePart[] {
    return [...parts, { type: 'tool', tool }];
}

/** Update a tool in the parts by toolCallId. */
function updateToolInParts(parts: MessagePart[], toolCallId: string, updater: (t: ToolCallData) => ToolCallData): MessagePart[] {
    return parts.map(p => {
        if (p.type === 'tool' && p.tool.toolCallId === toolCallId) {
            return { type: 'tool', tool: updater(p.tool) };
        }
        return p;
    });
}

/** Find the last non-done tool in parts (running or pending). */
function findLastActiveTool(parts: MessagePart[]): ToolCallData | undefined {
    for (let i = parts.length - 1; i >= 0; i--) {
        const p = parts[i];
        if (p.type === 'tool' && (p.tool.state === 'running' || p.tool.state === 'pending')) return p.tool;
    }
    return undefined;
}

/** Update the last active tool. Used by tool_input_append when we don't have toolCallId. */
function updateLastActiveTool(parts: MessagePart[], updater: (t: ToolCallData) => ToolCallData): MessagePart[] {
    const active = findLastActiveTool(parts);
    if (active) return updateToolInParts(parts, active.toolCallId, updater);
    return parts;
}

export function useChat() {
    const [messages, setMessages] = useState<ChatMessage[]>([]);
    const [isGenerating, setIsGenerating] = useState(false);
    const [currentThreadId, setCurrentThreadId] = useState<string | null>(null);
    const [tokenCount, setTokenCount] = useState(0);
    const [progress, setProgress] = useState<ProgressStatus>({});
    const [pendingMessages, setPendingMessages] = useState<PendingMessage[]>([]);
    const wsRef = useRef<AlmaWebSocket | null>(null);
    const streamingMsgRef = useRef<string | null>(null);
    const defaultModelRef = useRef<string>('');
    const threadIdRef = useRef<string | null>(null);

    useEffect(() => {
        threadIdRef.current = currentThreadId;
    }, [currentThreadId]);

    const setModel = useCallback((model: string) => {
        defaultModelRef.current = model;
    }, []);

    /* eslint-disable react-hooks/exhaustive-deps */
    const processPendingQueue = useCallback(() => {
        setPendingMessages(queue => {
            if (queue.length === 0) return queue;
            const [next, ...rest] = queue;
            setTimeout(() => doSend(next.text, true), 0);
            return rest;
        });
    }, []);
    /* eslint-enable react-hooks/exhaustive-deps */

    const doSend = useCallback(async (text: string, fromQueue = false) => {
        // Persist for up-arrow recall (cross-session)
        appendInputHistory(text);

        let threadId = threadIdRef.current;

        if (!threadId) {
            try {
                const title = text.slice(0, 50).replace(/\n/g, ' ') || 'New Chat';
                // Ensure CWD workspace exists, then create thread with it
                const workspace = await api.ensureWorkspace(process.cwd());
                const thread = await api.createThread(title, workspace.id);
                threadId = thread.id;
                threadIdRef.current = threadId;
                setCurrentThreadId(threadId);
                wsRef.current?.setActiveThread(threadId);
            } catch {
                return;
            }
        }

        if (fromQueue) {
            setMessages(prev => {
                let found = false;
                return prev.map(m => {
                    if (!found && m.role === 'user' && m.isPending && getTextFromParts(m.parts) === text) {
                        found = true;
                        return { ...m, isPending: false };
                    }
                    return m;
                });
            });
        } else {
            const userMsgId = nextMsgId();
            setMessages(prev => [...prev, { id: userMsgId, role: 'user', parts: [{ type: 'text', text }] }]);
        }

        const assistantId = nextMsgId();
        streamingMsgRef.current = assistantId;
        setProgress({});
        setMessages(prev => [...prev, { id: assistantId, role: 'assistant', parts: [], isStreaming: true }]);
        setIsGenerating(true);

        if (wsRef.current) {
            wsRef.current.sendMessage(threadId, text, defaultModelRef.current || undefined);
        }
    }, []);

    // -- WebSocket setup --
    useEffect(() => {
        const ws = new AlmaWebSocket();
        wsRef.current = ws;
        ws.connect();

        api.getDefaultModel().then(m => {
            if (m) defaultModelRef.current = m;
        });

        ws.on('stream', (event: StreamEvent) => {
            switch (event.type) {
                case 'text_delta': {
                    const delta = event.data as string;
                    const msgId = streamingMsgRef.current;
                    if (msgId) {
                        setMessages(prev => prev.map(m => (m.id === msgId ? { ...m, parts: appendText(m.parts, delta) } : m)));
                        setTokenCount(c => c + 1);
                    }
                    break;
                }

                case 'reasoning_delta': {
                    const delta = event.data as string;
                    const msgId = streamingMsgRef.current;
                    if (msgId) {
                        setMessages(prev => prev.map(m => (m.id === msgId ? { ...m, thinking: (m.thinking || '') + delta } : m)));
                    }
                    break;
                }

                case 'tool_start': {
                    const { toolName, toolCallId, args } = event.data as {
                        toolName: string;
                        toolCallId: string;
                        args?: Record<string, unknown>;
                    };
                    const msgId = streamingMsgRef.current;
                    if (msgId) {
                        const newTool: ToolCallData = {
                            toolName,
                            toolCallId,
                            state: 'running',
                            args: args ? JSON.stringify(args) : undefined,
                        };
                        setMessages(prev => prev.map(m => (m.id === msgId ? { ...m, parts: addToolPart(m.parts, newTool) } : m)));
                    }
                    break;
                }

                case 'tool_output': {
                    const { state, output, errorText } = event.data as {
                        partIndex: number;
                        state: string;
                        output: unknown;
                        errorText?: string;
                    };
                    const msgId = streamingMsgRef.current;
                    if (msgId) {
                        setMessages(prev =>
                            prev.map(m => {
                                if (m.id !== msgId) return m;
                                const active = findLastActiveTool(m.parts);
                                if (!active) return m;
                                // Map server states to TUI states:
                                // 'result'/'output-available' → 'done'
                                // 'error'/'output-error' → 'error'
                                // 'input-streaming'/'input-available'/'call'/'partial-call' → keep 'running'
                                const newState =
                                    state === 'result' || state === 'output-available'
                                        ? 'done'
                                        : state === 'error' || state === 'output-error'
                                          ? 'error'
                                          : active.state; // keep current state for intermediate states
                                return {
                                    ...m,
                                    parts: updateToolInParts(m.parts, active.toolCallId, t => ({
                                        ...t,
                                        state: newState as ToolCallData['state'],
                                        output: errorText || (output !== undefined ? formatOutput(output) : t.output),
                                    })),
                                };
                            })
                        );
                    }
                    break;
                }

                case 'tool_update': {
                    const { toolCallId, updates } = event.data as {
                        partIndex: number;
                        toolCallId?: string;
                        updates: Record<string, unknown>;
                    };
                    const msgId = streamingMsgRef.current;
                    if (msgId) {
                        setMessages(prev =>
                            prev.map(m => {
                                if (m.id !== msgId) return m;
                                const updater = (t: ToolCallData): ToolCallData => {
                                    const newState = updates.state as string | undefined;
                                    const resolvedState = (
                                        newState === 'result' || newState === 'output-available'
                                            ? 'done'
                                            : newState === 'error' || newState === 'output-error'
                                              ? 'error'
                                              : t.state
                                    ) as ToolCallData['state'];
                                    return {
                                        ...t,
                                        state: resolvedState,
                                        args: updates.args ? JSON.stringify(updates.args) : t.args,
                                        output: updates.output ? formatOutput(updates.output) : t.output,
                                    };
                                };
                                return {
                                    ...m,
                                    parts: toolCallId ? updateToolInParts(m.parts, toolCallId, updater) : updateLastActiveTool(m.parts, updater),
                                };
                            })
                        );
                    }
                    break;
                }

                // Streaming tool input args (key by key, e.g. command, file_path)
                case 'tool_input_append': {
                    const { inputKey, text } = event.data as {
                        partIndex: number;
                        inputKey: string;
                        text: string;
                    };
                    const msgId = streamingMsgRef.current;
                    if (msgId) {
                        setMessages(prev =>
                            prev.map(m => {
                                if (m.id !== msgId) return m;
                                return {
                                    ...m,
                                    parts: updateLastActiveTool(m.parts, t => {
                                        // Parse existing args, append to the key, re-serialize
                                        let argsObj: Record<string, string> = {};
                                        if (t.args) {
                                            try {
                                                argsObj = JSON.parse(t.args);
                                            } catch {
                                                argsObj = {};
                                            }
                                        }
                                        argsObj[inputKey] = (argsObj[inputKey] || '') + text;
                                        return { ...t, args: JSON.stringify(argsObj) };
                                    }),
                                };
                            })
                        );
                    }
                    break;
                }

                // Streaming tool stdout/stderr (real-time Bash output etc.)
                case 'tool_streaming': {
                    const { toolCallId: tcId, stream } = event.data as {
                        toolCallId: string;
                        stream: { stdout?: string; stderr?: string };
                    };
                    const msgId = streamingMsgRef.current;
                    if (msgId) {
                        setMessages(prev =>
                            prev.map(m => {
                                if (m.id !== msgId) return m;
                                const chunk = (stream.stdout || '') + (stream.stderr || '');
                                if (!chunk) return m;
                                return {
                                    ...m,
                                    parts: tcId
                                        ? updateToolInParts(m.parts, tcId, t => ({
                                              ...t,
                                              output: (t.output || '') + chunk,
                                          }))
                                        : updateLastActiveTool(m.parts, t => ({
                                              ...t,
                                              output: (t.output || '') + chunk,
                                          })),
                                };
                            })
                        );
                    }
                    break;
                }

                case 'progress': {
                    const d = event.data as ProgressData;
                    setProgress(prev => {
                        const next = { ...prev };
                        if (d.category === 'memory') {
                            next.memory = {
                                stage: d.stage,
                                message: d.message,
                                count: Array.isArray(d.retrievedMemories) ? d.retrievedMemories.length : undefined,
                            };
                        } else if (d.category === 'skill') {
                            next.skill = {
                                stage: d.stage,
                                message: d.message,
                                count: Array.isArray(d.selectedSkills) ? d.selectedSkills.length : undefined,
                            };
                        } else if (d.category === 'tool_analysis') {
                            next.toolAnalysis = {
                                stage: d.stage,
                                message: d.message,
                            };
                        }
                        return next;
                    });
                    break;
                }

                case 'generating': {
                    const { isGenerating: gen } = event.data as { isGenerating: boolean };
                    setIsGenerating(gen);
                    if (gen && !streamingMsgRef.current) {
                        const id = nextMsgId();
                        streamingMsgRef.current = id;
                        setMessages(prev => [...prev, { id, role: 'assistant', parts: [], isStreaming: true }]);
                    }
                    break;
                }

                case 'done': {
                    const msgId = streamingMsgRef.current;
                    if (msgId) {
                        setMessages(prev => prev.map(m => (m.id === msgId ? { ...m, isStreaming: false } : m)));
                    }
                    streamingMsgRef.current = null;
                    setIsGenerating(false);
                    setProgress({});
                    processPendingQueue();
                    break;
                }

                case 'error': {
                    const { error } = event.data as { error: string };
                    const msgId = streamingMsgRef.current;
                    if (msgId) {
                        setMessages(prev =>
                            prev.map(m =>
                                m.id === msgId
                                    ? {
                                          ...m,
                                          parts: appendText(m.parts, (getTextFromParts(m.parts) ? '\n\n' : '') + `Error: ${error}`),
                                          isStreaming: false,
                                      }
                                    : m
                            )
                        );
                    }
                    streamingMsgRef.current = null;
                    setIsGenerating(false);
                    setProgress({});
                    processPendingQueue();
                    break;
                }
            }
        });

        return () => {
            ws.disconnect();
        };
    }, [processPendingQueue]);

    const sendMessage = useCallback(
        async (text: string) => {
            if (!text.trim()) return;

            if (isGenerating) {
                setPendingMessages(q => [...q, { text }]);
                setMessages(prev => [...prev, { id: nextMsgId(), role: 'user', parts: [{ type: 'text', text }], isPending: true }]);
                return;
            }

            await doSend(text);
        },
        [isGenerating, doSend]
    );

    const cancelGeneration = useCallback(() => {
        const threadId = threadIdRef.current;
        if (threadId && wsRef.current) {
            wsRef.current.cancelGeneration(threadId);
        }
        setIsGenerating(false);
        setProgress({});
        const msgId = streamingMsgRef.current;
        if (msgId) {
            setMessages(prev => prev.map(m => (m.id === msgId ? { ...m, isStreaming: false } : m)));
        }
        streamingMsgRef.current = null;
    }, []);

    const loadThread = useCallback(async (threadId: string) => {
        setCurrentThreadId(threadId);
        threadIdRef.current = threadId;
        wsRef.current?.setActiveThread(threadId);
        setMessages([]);
        setTokenCount(0);
        setProgress({});
        setPendingMessages([]);
        streamingMsgRef.current = null;

        try {
            const msgs = await api.getMessages(threadId, 100);
            if (Array.isArray(msgs)) {
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                const chatMessages: ChatMessage[] = msgs.map((m: Record<string, any>) => {
                    const rawParts: unknown[] = m.message?.parts || m.content || [];

                    // Build ordered parts array from raw data
                    const parts: MessagePart[] = [];
                    for (const rp of rawParts) {
                        const p = rp as Record<string, unknown>;
                        if (p.type === 'text' && p.text) {
                            parts.push({ type: 'text', text: p.text as string });
                        } else if (p.type === 'reasoning') {
                            // reasoning handled separately below
                        } else if (p.type === 'tool-invocation' || (p.type && String(p.type).startsWith('tool'))) {
                            parts.push({
                                type: 'tool',
                                tool: {
                                    toolName: (p.toolName as string) || String(p.type).replace(/^tool-/, '') || 'unknown',
                                    toolCallId: (p.toolCallId as string) || nextMsgId(),
                                    state: (p.state === 'result' ? 'done' : p.state === 'error' ? 'error' : 'done') as ToolCallData['state'],
                                    args: p.args ? JSON.stringify(p.args) : undefined,
                                    output: p.output ? formatOutput(p.output) : undefined,
                                },
                            });
                        }
                    }

                    const thinkingParts = rawParts
                        .filter((p): p is Record<string, unknown> => (p as Record<string, unknown>).type === 'reasoning')
                        .map(p => ((p as Record<string, unknown>).text || (p as Record<string, unknown>).reasoning) as string)
                        .join('');

                    return {
                        id: m.id || nextMsgId(),
                        role: m.message?.role || m.role || 'user',
                        parts: parts.length > 0 ? parts : [{ type: 'text' as const, text: '' }],
                        thinking: thinkingParts || undefined,
                    };
                });
                setMessages(chatMessages);
            }
        } catch {
            // Failed to load messages
        }
    }, []);

    const clearMessages = useCallback(() => {
        setMessages([]);
        setCurrentThreadId(null);
        threadIdRef.current = null;
        setTokenCount(0);
        setProgress({});
        setPendingMessages([]);
        streamingMsgRef.current = null;
        wsRef.current?.setActiveThread(null);
    }, []);

    /**
     * Pop the last pending message off the queue (for editing via up-arrow).
     * Returns the text of the popped message, or null if queue is empty.
     * Since setState is sync in React 18 batching, we use the updater form
     * and track the popped value via a local ref.
     */
    const popPendingMessage = useCallback((): string | null => {
        // Read current queue synchronously via ref trick:
        // setState updater runs synchronously within the same tick in React.
        let poppedText: string | null = null;
        setPendingMessages(queue => {
            if (queue.length === 0) return queue;
            poppedText = queue[queue.length - 1].text;
            return queue.slice(0, -1);
        });
        // poppedText is set by the updater above (synchronous in React 18)
        if (poppedText !== null) {
            const text = poppedText;
            setMessages(prev => {
                // Find last matching pending user message and remove it
                const idx = prev.findLastIndex(m => m.role === 'user' && m.isPending && getTextFromParts(m.parts) === text);
                if (idx >= 0) return [...prev.slice(0, idx), ...prev.slice(idx + 1)];
                return prev;
            });
        }
        return poppedText;
    }, []);

    /**
     * Get full input history: current session user messages + cross-session file history.
     * Returns array with oldest first, newest last (deduplicated).
     */
    const getInputHistory = useCallback((): string[] => {
        // Start with file history
        const fileHistory = loadInputHistory();
        // Append current session's user messages (non-pending)
        const sessionInputs: string[] = [];
        for (const m of messages) {
            if (m.role === 'user' && !m.isPending) {
                const text = getTextFromParts(m.parts);
                if (text.trim()) sessionInputs.push(text);
            }
        }
        // Merge: file history first, then session (dedup consecutive)
        const merged = [...fileHistory];
        for (const s of sessionInputs) {
            if (merged.length === 0 || merged[merged.length - 1] !== s) {
                merged.push(s);
            }
        }
        return merged;
    }, [messages]);

    return {
        messages,
        isGenerating,
        currentThreadId,
        tokenCount,
        progress,
        pendingCount: pendingMessages.length,
        pendingMessages: pendingMessages.map(p => p.text),
        sendMessage,
        cancelGeneration,
        popPendingMessage,
        getInputHistory,
        loadThread,
        clearMessages,
        setModel,
        isConnected: wsRef.current?.isConnected() ?? false,
    };
}

/** Extract concatenated text from parts (for matching pending messages etc). */
function getTextFromParts(parts: MessagePart[]): string {
    return parts
        .filter((p): p is Extract<MessagePart, { type: 'text' }> => p.type === 'text')
        .map(p => p.text)
        .join('');
}

function formatOutput(output: unknown): string {
    if (!output) return '';
    if (typeof output === 'string') return output;
    if (typeof output === 'object') {
        const obj = output as Record<string, unknown>;
        if ('stdout' in obj || 'exitCode' in obj) {
            let r = '';
            if (obj.stdout) r += String(obj.stdout);
            if (obj.stderr) r += (r ? '\n' : '') + String(obj.stderr);
            if (obj.exitCode !== undefined && obj.exitCode !== 0) r += (r ? '\n' : '') + `exit code: ${obj.exitCode}`;
            return r.trim() || '(no output)';
        }
        if ('file_path' in obj) {
            return `Wrote ${obj.file_path} (${obj.bytes_written} bytes)`;
        }
        try {
            return JSON.stringify(obj, null, 2).slice(0, 500);
        } catch {
            return String(output);
        }
    }
    return String(output);
}
