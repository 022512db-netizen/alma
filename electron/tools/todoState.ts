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

let todoState: TodoState = {
    todos: [],
    threadId: null,
};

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
    todoState.todos = next.map(item => ({
        content: item.content,
        activeForm: item.activeForm,
        status: item.status,
        updatedAt: timestamp,
    }));
    // Use provided threadId, or fall back to currentThreadId
    const effectiveThreadId = threadId ?? currentThreadId;
    if (effectiveThreadId) {
        todoState.threadId = effectiveThreadId;
    }
    // Notify listeners of the change
    if (onTodoChangeCallback) {
        onTodoChangeCallback(todoState);
    }
    return todoState.todos;
}

export function getTodos(): TodoItem[] {
    return todoState.todos;
}

export function getTodoState(): TodoState {
    return todoState;
}

export function clearTodos(): void {
    todoState = {
        todos: [],
        threadId: null,
    };
    if (onTodoChangeCallback) {
        onTodoChangeCallback(todoState);
    }
}
