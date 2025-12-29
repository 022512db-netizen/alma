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

// Current thread ID for associating todos with threads
let currentThreadId: string | null = null;

export function setCurrentThreadId(threadId: string | null): void {
    currentThreadId = threadId;
}

export function getCurrentThreadId(): string | null {
    return currentThreadId;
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

    // Use provided threadId, or fall back to currentThreadId
    const effectiveThreadId = threadId ?? currentThreadId;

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

export function getTodos(): TodoItem[] {
    if (currentThreadId) {
        return todosByThread.get(currentThreadId) ?? [];
    }
    return [];
}

export function getTodosForThread(threadId: string): TodoItem[] {
    return todosByThread.get(threadId) ?? [];
}

export function getTodoState(): TodoState {
    const todos = currentThreadId ? (todosByThread.get(currentThreadId) ?? []) : [];
    return {
        todos,
        threadId: currentThreadId,
    };
}

export function getTodoStateForThread(threadId: string): TodoState {
    return {
        todos: todosByThread.get(threadId) ?? [],
        threadId,
    };
}

export function clearTodos(): void {
    if (currentThreadId) {
        todosByThread.delete(currentThreadId);
    }
    if (onTodoChangeCallback) {
        onTodoChangeCallback({
            todos: [],
            threadId: currentThreadId,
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
