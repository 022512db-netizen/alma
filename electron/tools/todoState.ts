import { toolHooksContext } from './toolHooks';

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

// Store todos per thread to support switching between threads
const todosByThread = new Map<string, TodoItem[]>();

/**
 * @deprecated Use toolHooksContext instead. This is kept for backward compatibility.
 * The context is now obtained from toolHooksContext (AsyncLocalStorage).
 */
// eslint-disable-next-line @typescript-eslint/no-unused-vars
export function setCurrentThreadId(_threadId: string | null): void {
    // No-op: context is now obtained from toolHooksContext
}

/**
 * @deprecated Use toolHooksContext.getContext()?.threadId instead.
 * Returns the threadId from toolHooksContext for backward compatibility.
 */
export function getCurrentThreadId(): string | null {
    return toolHooksContext.getContext()?.threadId ?? null;
}

// Callback for broadcasting todo updates
type TodoChangeCallback = (state: TodoState) => void;
let onTodoChangeCallback: TodoChangeCallback | null = null;

export function setTodoChangeCallback(callback: TodoChangeCallback | null): void {
    onTodoChangeCallback = callback;
}

export function writeTodos(next: Omit<TodoItem, 'updatedAt'>[], threadId?: string): TodoItem[] {
    const timestamp = new Date().toISOString();
    const todos = next.map(item => ({
        content: item.content,
        activeForm: item.activeForm,
        status: item.status,
        updatedAt: timestamp,
    }));

    // Use provided threadId, or get from toolHooksContext
    const effectiveThreadId = threadId ?? toolHooksContext.getContext()?.threadId ?? null;

    // Store todos for this thread
    if (effectiveThreadId) {
        todosByThread.set(effectiveThreadId, todos);
    }

    // Notify listeners of the change
    if (onTodoChangeCallback) {
        onTodoChangeCallback({
            todos,
            threadId: effectiveThreadId,
        });
    }
    return todos;
}

/**
 * go-bridge(b79): POST /api/todos once the Go server built the list (fields
 * kept, one timestamp): store it and notify, as writeTodos does. An HTTP
 * request has no tool-call context, so the thread is the body's or none.
 */
export function storeTodosFromGo(todos: TodoItem[], threadId: string | null): void {
    if (threadId) todosByThread.set(threadId, todos);
    onTodoChangeCallback?.({ todos, threadId });
}

export function getTodos(): TodoItem[] {
    const threadId = toolHooksContext.getContext()?.threadId;
    if (threadId) {
        return todosByThread.get(threadId) ?? [];
    }
    return [];
}

export function getTodosForThread(threadId: string): TodoItem[] {
    return todosByThread.get(threadId) ?? [];
}

export function getTodoState(): TodoState {
    const threadId = toolHooksContext.getContext()?.threadId ?? null;
    const todos = threadId ? (todosByThread.get(threadId) ?? []) : [];
    return {
        todos,
        threadId,
    };
}

export function getTodoStateForThread(threadId: string): TodoState {
    return {
        todos: todosByThread.get(threadId) ?? [],
        threadId,
    };
}

export function clearTodos(): void {
    const threadId = toolHooksContext.getContext()?.threadId ?? null;
    if (threadId) {
        todosByThread.delete(threadId);
    }
    if (onTodoChangeCallback) {
        onTodoChangeCallback({
            todos: [],
            threadId,
        });
    }
}

export function clearTodosForThread(threadId: string): void {
    todosByThread.delete(threadId);
    if (onTodoChangeCallback) {
        onTodoChangeCallback({
            todos: [],
            threadId,
        });
    }
}
