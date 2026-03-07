import { randomUUID } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { homedir } from 'node:os';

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
    /** Agent messages / execution log entries */
    messages?: Array<{ role: string; content: string; timestamp: string }>;
};

const TASKS_DIR = join(homedir(), '.config', 'alma', 'tasks');
const TASKS_FILE = join(TASKS_DIR, 'tasks.json');

const tasks = new Map<string, TaskRecord>();

// ─── Persistence ────────────────────────────────────────────

function persistTasks(): void {
    try {
        if (!existsSync(TASKS_DIR)) mkdirSync(TASKS_DIR, { recursive: true });
        // Only persist recent tasks (last 7 days) to avoid unbounded growth
        const cutoff = Date.now() - 7 * 24 * 60 * 60 * 1000;
        const recent = Array.from(tasks.values()).filter(t => new Date(t.updatedAt).getTime() > cutoff);
        writeFileSync(TASKS_FILE, JSON.stringify(recent, null, 2));
    } catch (err) {
        console.error('[TaskManager] Failed to persist tasks:', err);
    }
}

function loadTasks(): void {
    try {
        if (!existsSync(TASKS_FILE)) return;
        const data = JSON.parse(readFileSync(TASKS_FILE, 'utf-8'));
        if (!Array.isArray(data)) return;
        for (const t of data) {
            if (t.id) tasks.set(t.id, t);
        }
        console.log(`[TaskManager] Loaded ${tasks.size} tasks from disk`);
    } catch (err) {
        console.error('[TaskManager] Failed to load tasks:', err);
    }
}

// Load on module init
loadTasks();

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
    persistTasks();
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
    persistTasks();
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
    persistTasks();
    return existing;
}

/** Append a message to a task's execution log (persisted to disk). */
export function appendTaskMessage(taskId: string, role: string, content: string): void {
    const existing = tasks.get(taskId);
    if (!existing) return;
    if (!existing.messages) existing.messages = [];
    existing.messages.push({ role, content, timestamp: new Date().toISOString() });
    existing.updatedAt = new Date().toISOString();
    // Persist, but throttle — don't write on every single chunk
    if (existing.messages.length % 5 === 0 || role === 'system') {
        persistTasks();
    }
}

// Task completion listeners for event-driven systems (e.g. MissionExecutor)
type TaskCompletionListener = (taskId: string, result: TaskResult) => void;
const completionListeners: TaskCompletionListener[] = [];
export function onTaskCompletion(listener: TaskCompletionListener): () => void {
    completionListeners.push(listener);
    return () => {
        const idx = completionListeners.indexOf(listener);
        if (idx >= 0) completionListeners.splice(idx, 1);
    };
}

export function updateTaskResult(taskId: string, result: TaskResult): TaskRecord | undefined {
    const existing = tasks.get(taskId);
    if (!existing) return undefined;
    existing.result = result;
    existing.status = result.success ? 'completed' : 'failed';
    existing.updatedAt = new Date().toISOString();
    tasks.set(taskId, existing);
    persistTasks();

    // Notify listeners (event-driven mission execution)
    for (const listener of completionListeners) {
        try {
            listener(taskId, result);
        } catch (err) {
            console.error('[TaskManager] Completion listener error:', err);
        }
    }

    return existing;
}
