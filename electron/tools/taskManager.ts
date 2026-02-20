import { randomUUID } from 'node:crypto';

export type SubagentType = 'general-purpose' | 'statusline-setup' | 'Explore' | 'Plan' | 'alma-guide' | 'alma-operator' | 'coder';

export type TaskStatus = 'created' | 'resumed' | 'running' | 'completed' | 'failed';

export type TaskResult = {
    success: boolean;
    result: string;
    error?: string;
    completedAt: string;
};

export type TaskRecord = {
    id: string;
    description: string;
    prompt: string;
    subagentType: SubagentType;
    model?: string;
    resumeFrom?: string;
    runInBackground?: boolean;
    status: TaskStatus;
    result?: TaskResult;
    createdAt: string;
    updatedAt: string;
};

const tasks = new Map<string, TaskRecord>();

export function createTask(
    description: string,
    prompt: string,
    subagentType: SubagentType,
    model?: string,
    resumeFrom?: string,
    runInBackground?: boolean
): TaskRecord {
    const now = new Date().toISOString();
    const task: TaskRecord = {
        id: randomUUID(),
        description,
        prompt,
        subagentType,
        model,
        resumeFrom,
        runInBackground,
        status: resumeFrom ? 'resumed' : 'created',
        createdAt: now,
        updatedAt: now,
    };
    tasks.set(task.id, task);
    return task;
}

export function resumeTask(taskId: string, prompt: string, runInBackground?: boolean): TaskRecord | undefined {
    const existing = tasks.get(taskId);
    if (!existing) return undefined;
    existing.prompt = prompt;
    existing.status = 'resumed';
    existing.runInBackground = runInBackground;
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

export function updateTaskStatus(taskId: string, status: TaskStatus): TaskRecord | undefined {
    const existing = tasks.get(taskId);
    if (!existing) return undefined;
    existing.status = status;
    existing.updatedAt = new Date().toISOString();
    tasks.set(taskId, existing);
    return existing;
}

export function updateTaskResult(taskId: string, result: TaskResult): TaskRecord | undefined {
    const existing = tasks.get(taskId);
    if (!existing) return undefined;
    existing.result = result;
    existing.status = result.success ? 'completed' : 'failed';
    existing.updatedAt = new Date().toISOString();
    tasks.set(taskId, existing);
    return existing;
}
