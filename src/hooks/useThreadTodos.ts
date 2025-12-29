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

/**
 * Extract the last TodoWrite result from messages
 */
function extractTodosFromMessages(messages: UIMessage[] | undefined): TodoItem[] {
    if (!messages || messages.length === 0) {
        return [];
    }

    // Iterate messages in reverse to find the last TodoWrite
    for (let i = messages.length - 1; i >= 0; i--) {
        const message = messages[i];
        if (message.role === 'assistant' && message.parts) {
            // Iterate parts in reverse to find the last TodoWrite in this message
            for (let j = message.parts.length - 1; j >= 0; j--) {
                const part = message.parts[j] as ToolPart;
                // Tool type is "tool-TodoWrite", not toolName
                if (part.type === 'tool-TodoWrite') {
                    // Get todos from output (execution result) or input (if output not available)
                    const outputTodos = part.output?.todos;
                    const inputTodos = part.input?.todos;
                    const todos = outputTodos ?? inputTodos;
                    if (todos && todos.length > 0) {
                        // Ensure todos have updatedAt field
                        return todos.map(t => ({
                            content: t.content,
                            activeForm: t.activeForm,
                            status: t.status as TodoStatus,
                            updatedAt: (t as TodoItem).updatedAt ?? new Date().toISOString(),
                        }));
                    }
                }
            }
        }
    }

    return [];
}

export function useThreadTodos(messages: UIMessage[] | undefined) {
    // State to hold the current todos (from messages or WebSocket updates)
    const [realtimeTodos, setRealtimeTodos] = useState<TodoItem[] | null>(null);

    // Extract todos from messages
    const messagesBasedTodos = useMemo(() => extractTodosFromMessages(messages), [messages]);

    // Use realtime todos if available (from WebSocket), otherwise use messages-based
    const todos = realtimeTodos ?? messagesBasedTodos;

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
    const updateTodos = useCallback((newTodos: TodoItem[]) => {
        setRealtimeTodos(newTodos);
    }, []);

    // Clear realtime todos (when switching threads)
    const clearRealtimeTodos = useCallback(() => {
        setRealtimeTodos(null);
    }, []);

    return {
        todos,
        updateTodos,
        clearRealtimeTodos,
    };
}
