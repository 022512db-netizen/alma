import { randomUUID } from 'node:crypto';

export type SubagentType = 'general-purpose' | 'statusline-setup' | 'Explore' | 'Plan';

export type TaskRecord = {
    id: string;
    description: string;
    prompt: string;
    subagentType: SubagentType;
    model?: string;
    resumeFrom?: string;
    status: 'created' | 'resumed';
    createdAt: string;
    updatedAt: string;
};

const tasks = new Map<string, TaskRecord>();

export function createTask(description: string, prompt: string, subagentType: SubagentType, model?: string, resumeFrom?: string): TaskRecord {
    const now = new Date().toISOString();
    const task: TaskRecord = {
        id: randomUUID(),
        description,
        prompt,
        subagentType,
        model,
        resumeFrom,
        status: resumeFrom ? 'resumed' : 'created',
        createdAt: now,
        updatedAt: now,
    };
    tasks.set(task.id, task);
    return task;
}

export function resumeTask(taskId: string, prompt: string): TaskRecord | undefined {
    const existing = tasks.get(taskId);
    if (!existing) return undefined;
    existing.prompt = prompt;
    existing.status = 'resumed';
    existing.updatedAt = new Date().toISOString();
    tasks.set(taskId, existing);
    return existing;
}

export function getTask(taskId: string): TaskRecord | undefined {
    return tasks.get(taskId);
}

export function listTasks(): TaskRecord[] {
    return Array.from(tasks.values());
}
