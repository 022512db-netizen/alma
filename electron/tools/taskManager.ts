import { randomUUID } from 'node:crypto';
import { appendFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { homedir } from 'node:os';
import { syncTaskResultToCrew, syncTaskStatusToCrew } from './agentCrewService';
import { getWorkspaceRoot } from './utils';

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
    agentProfileId?: string;
    agentProfileName?: string;
    agentExecutionMode?: SubagentType;
    missionId?: string;
    runId?: string;
    handoffId?: string;
    model?: string;
    resumeFrom?: string;
    runInBackground?: boolean;
    parentThreadId?: string;
    parentMessageId?: string;
    parentToolCallId?: string;
    /**
     * Absolute workspace directory this task belongs to, captured at creation time.
     * Subagents resolve their cwd from this so they keep the parent thread's
     * workspace even when executed outside the originating AsyncLocalStorage
     * context (e.g. background resume after the turn ended or an app restart).
     */
    workspacePath?: string;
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

// Startup cleanup: mark all running/created tasks as failed
// (process died on restart, these agents are gone)
let cleanedCount = 0;
for (const [, task] of tasks) {
    if (task.status === 'running' || task.status === 'created') {
        task.status = 'completed';
        task.result = {
            success: false,
            result: '',
            error: 'Process terminated on app restart',
            completedAt: new Date().toISOString(),
        };
        syncTaskResultToCrew(task.id, task.result);
        cleanedCount++;
    }
}
if (cleanedCount > 0) {
    persistTasks();
    console.log(`[TaskManager] Cleaned up ${cleanedCount} zombie tasks from previous session`);
}

export function createTask(
    description: string,
    prompt: string,
    subagentType: SubagentType,
    model?: string,
    resumeFrom?: string,
    runInBackground?: boolean,
    metadata?: {
        agentProfileId?: string;
        agentProfileName?: string;
        agentExecutionMode?: SubagentType;
        missionId?: string;
        runId?: string;
        handoffId?: string;
        parentThreadId?: string;
        parentMessageId?: string;
        parentToolCallId?: string;
        workspacePath?: string;
    }
): TaskRecord {
    const now = new Date().toISOString();
    const task: TaskRecord = {
        id: randomUUID(),
        description,
        prompt,
        subagentType,
        agentProfileId: metadata?.agentProfileId,
        agentProfileName: metadata?.agentProfileName,
        agentExecutionMode: metadata?.agentExecutionMode,
        missionId: metadata?.missionId,
        runId: metadata?.runId,
        handoffId: metadata?.handoffId,
        model,
        resumeFrom,
        runInBackground,
        parentThreadId: metadata?.parentThreadId,
        parentMessageId: metadata?.parentMessageId,
        parentToolCallId: metadata?.parentToolCallId,
        // Capture the workspace from the ambient context at creation time. Callers
        // outside the workspace AsyncLocalStorage (e.g. resume) pass it explicitly.
        workspacePath: metadata?.workspacePath ?? getWorkspaceRoot(),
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

export function updateTaskMetadata(
    taskId: string,
    metadata: Partial<
        Pick<
            TaskRecord,
            | 'missionId'
            | 'runId'
            | 'handoffId'
            | 'agentProfileId'
            | 'agentProfileName'
            | 'agentExecutionMode'
            | 'parentThreadId'
            | 'parentMessageId'
            | 'parentToolCallId'
        >
    >
): TaskRecord | undefined {
    const existing = tasks.get(taskId);
    if (!existing) return undefined;

    Object.assign(existing, metadata);
    existing.updatedAt = new Date().toISOString();
    tasks.set(taskId, existing);
    persistTasks();
    return existing;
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
    syncTaskStatusToCrew(taskId, status);
    return existing;
}

const TASK_LOGS_DIR = join(TASKS_DIR, 'logs');

/** Append a message to a task's execution log — written immediately to per-task JSONL file. */
export function appendTaskMessage(taskId: string, role: string, content: string): void {
    const existing = tasks.get(taskId);
    if (!existing) return;
    if (!existing.messages) existing.messages = [];
    const entry = { role, content, timestamp: new Date().toISOString() };
    existing.messages.push(entry);
    existing.updatedAt = new Date().toISOString();

    // Append to per-task JSONL file on disk (survives restarts)
    try {
        if (!existsSync(TASK_LOGS_DIR)) mkdirSync(TASK_LOGS_DIR, { recursive: true });
        appendFileSync(join(TASK_LOGS_DIR, `${taskId}.jsonl`), JSON.stringify(entry) + '\n');
    } catch (err) {
        console.error(`[TaskManager] Failed to append log for ${taskId}:`, err);
    }
}

/** Update the last message in-memory if it has the same role, otherwise append.
 *  Does NOT write to JSONL (streaming updates are transient; final value written on flush). */
export function updateLastTaskMessage(taskId: string, role: string, content: string): void {
    const existing = tasks.get(taskId);
    if (!existing) return;
    if (!existing.messages) existing.messages = [];

    const last = existing.messages[existing.messages.length - 1];
    if (last && last.role === role) {
        last.content = content;
        last.timestamp = new Date().toISOString();
    } else {
        existing.messages.push({ role, content, timestamp: new Date().toISOString() });
    }
    existing.updatedAt = new Date().toISOString();
}

/** Persist the last in-memory message to JSONL on disk (call when streaming text is finalized). */
export function flushLastTaskMessage(taskId: string): void {
    const existing = tasks.get(taskId);
    if (!existing?.messages?.length) return;
    const last = existing.messages[existing.messages.length - 1];
    try {
        if (!existsSync(TASK_LOGS_DIR)) mkdirSync(TASK_LOGS_DIR, { recursive: true });
        appendFileSync(join(TASK_LOGS_DIR, `${taskId}.jsonl`), JSON.stringify(last) + '\n');
    } catch (err) {
        console.error(`[TaskManager] Failed to flush log for ${taskId}:`, err);
    }
}

/** Read persisted log entries for a task from disk. */
export function getTaskMessages(taskId: string): Array<{ role: string; content: string; timestamp: string }> {
    const logFile = join(TASK_LOGS_DIR, `${taskId}.jsonl`);
    if (!existsSync(logFile)) return [];
    try {
        return readFileSync(logFile, 'utf-8')
            .split('\n')
            .filter(Boolean)
            .map(line => JSON.parse(line));
    } catch {
        return [];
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
    syncTaskResultToCrew(taskId, result);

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
