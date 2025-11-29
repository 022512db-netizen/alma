export type TodoStatus = 'pending' | 'in_progress' | 'completed';

export type TodoItem = {
    content: string;
    activeForm?: string;
    status: TodoStatus;
    updatedAt: string;
};

let todoItems: TodoItem[] = [];

export function writeTodos(next: Omit<TodoItem, 'updatedAt'>[]): TodoItem[] {
    const timestamp = new Date().toISOString();
    todoItems = next.map(item => ({
        content: item.content,
        activeForm: item.activeForm,
        status: item.status,
        updatedAt: timestamp,
    }));
    return todoItems;
}

export function getTodos(): TodoItem[] {
    return todoItems;
}
