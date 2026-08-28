import { useMemo, useCallback, useState, useEffect } from 'react';
import type { UIMessage } from 'ai';

export type TodoStatus = 'pending' | 'in_progress' | 'completed';

export type TodoItem = {
    content: string;
    activeForm?: string;
    status: TodoStatus;
    updatedAt: string;
};

export type TodoState = {
    todos: TodoItem[];
    threadId: string | null;
};

// Type for tool parts in UIMessage
interface ToolPart {
    type?: string;
    toolCallId?: string;
    state?: string;
    input?: { todos?: Array<{ content: string; activeForm?: string; status: string }> };
    output?: { todos?: TodoItem[]; count?: number; savedAt?: string };
}

// Per-message memo for the reverse scan below. `messages` changes identity on
// every streaming delta flush (~25×/s), and a thread with no TodoWrite at all
// made this scan walk every part of every message on each flush. Message
// objects are replaced, never mutated, so caching by identity is exact — only
// the streaming message is re-scanned.
const messageTodosCache = new WeakMap<UIMessage, TodoItem[] | null>();

function todosOfMessage(message: UIMessage): TodoItem[] | null {
    const cached = messageTodosCache.get(message);
    if (cached !== undefined) return cached;
    let result: TodoItem[] | null = null;
    if (message.role === 'assistant' && message.parts) {
        // Iterate parts in reverse to find the last TodoWrite in this message
        for (let j = message.parts.length - 1; j >= 0 && !result; j--) {
            const part = message.parts[j] as ToolPart;
            // Tool type is "tool-TodoWrite", not toolName
            if (part.type === 'tool-TodoWrite') {
                // Get todos from output (execution result) or input (if output not available)
                const outputTodos = part.output?.todos;
                const inputTodos = part.input?.todos;
                const todos = outputTodos ?? inputTodos;
                if (Array.isArray(todos) && todos.length > 0) {
                    // Ensure todos have updatedAt field
                    result = todos.map(t => ({
                        content: t.content,
                        activeForm: t.activeForm,
                        status: t.status as TodoStatus,
                        updatedAt: (t as TodoItem).updatedAt ?? new Date().toISOString(),
                    }));
                }
            }
        }
    }
    messageTodosCache.set(message, result);
    return result;
}

/**
 * Extract the last TodoWrite result from messages
 */
function extractTodosFromMessages(messages: UIMessage[] | undefined): TodoItem[] {
    if (!messages || messages.length === 0) {
        return [];
    }

    // Iterate messages in reverse to find the last TodoWrite
    for (let i = messages.length - 1; i >= 0; i--) {
        const todos = todosOfMessage(messages[i]);
        if (todos) return todos;
    }

    return [];
}

// Track cleared threads globally so it persists across hook instances
const clearedThreadIds = new Set<string>();

export function useThreadTodos(messages: UIMessage[] | undefined, threadId?: string) {
    // State to hold the current todos (from messages or WebSocket updates)
    const [realtimeTodos, setRealtimeTodos] = useState<TodoItem[] | null>(null);
    // Track if current thread is manually cleared
    const [manuallyCleared, setManuallyCleared] = useState(() => (threadId ? clearedThreadIds.has(threadId) : false));

    // Sync manuallyCleared state when threadId changes
    useEffect(() => {
        if (threadId) {
            setManuallyCleared(clearedThreadIds.has(threadId));
        }
    }, [threadId]);

    // Extract todos from messages
    const messagesBasedTodos = useMemo(() => extractTodosFromMessages(messages), [messages]);

    // Use realtime todos if available (from WebSocket), otherwise use messages-based
    // But return empty if user manually cleared
    const todos = manuallyCleared ? [] : (realtimeTodos ?? messagesBasedTodos);

    // Reset realtime todos when messages change significantly (e.g., thread switch)
    const messageCount = messages?.length ?? 0;
    useEffect(() => {
        // When messages change, check if we should keep realtime todos
        // If the messages already contain the latest todos, clear realtime state
        if (messagesBasedTodos.length > 0) {
            setRealtimeTodos(null);
        }
    }, [messageCount, messagesBasedTodos.length]);

    // Update todos from WebSocket
    const updateTodos = useCallback(
        (newTodos: TodoItem[]) => {
            setRealtimeTodos(newTodos);
            // Reset manually cleared flag when new todos arrive from WebSocket
            if (threadId) {
                clearedThreadIds.delete(threadId);
            }
            setManuallyCleared(false);
        },
        [threadId]
    );

    // Clear realtime todos (when switching threads)
    const clearRealtimeTodos = useCallback(() => {
        setRealtimeTodos(null);
    }, []);

    // Clear all todos (user-initiated)
    const clearTodos = useCallback(() => {
        if (threadId) {
            clearedThreadIds.add(threadId);
        }
        setManuallyCleared(true);
    }, [threadId]);

    return {
        todos,
        updateTodos,
        clearRealtimeTodos,
        clearTodos,
    };
}
