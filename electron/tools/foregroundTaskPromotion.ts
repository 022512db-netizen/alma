/**
 * A steer moves a running foreground Task to the background.
 *
 * A message sent while a turn runs is a steer: it waits in the thread's
 * queue for the turn's next step boundary (stopOnPendingSteering). A
 * foreground Task holds its step until the subagent is done, so the user's
 * message sat unanswered — the main conversation only "thinking" — for the
 * whole run (Discord, 2026-11-22: delegating to `developer` blocked the main
 * session until the developer finished).
 *
 * So when a steer is queued, every foreground Task the thread's turn is
 * waiting on is promoted, as Bash auto-promotes a long command: the run goes
 * on as a background task (runInBackground, TaskOutput can wait for it), the
 * Task call answers at once with PROMOTED_TASK_MESSAGE, the step ends, the
 * steer is folded in, and the subagent's result later resumes the thread
 * through the background-task resume path (setupBackgroundTaskResume).
 *
 * The Go server's own runs do the same (server-go/internal/turns/task_run.go).
 */

/** The Task answer of a promoted run (native_task.go taskPromotedMessage). */
export const PROMOTED_TASK_MESSAGE =
    "The user sent a new message while this agent was working, so the agent was moved to the background to let you answer it. It is still running, the user can still see its progress, and the conversation resumes automatically with its result when it finishes. Read the user's new message and respond to it now. If it changes what the agent should do, say so (you can stop waiting for it, or start a new Task with the corrected instructions); if you need the agent's result to answer, wait for it with TaskOutput (block: true).";

/** The Task answer of a foreground run moved to background on parent stream timeout (native_task.go taskTimeoutPromotedMessage). */
export function timeoutPromotedTaskMessage(taskId: string): string {
    return `The foreground wait timed out while this agent was still working, so the agent was moved to the background. It is still running (taskId: "${taskId}"), the user can still see its progress, and the conversation resumes automatically with its result when it finishes. Call TaskOutput(task_id: "${taskId}", block: true) to wait for its result.`;
}

export type PromotionReason = 'steer' | 'timeout';

/** Moves one run to the background; false when it cannot (it already finished). */
type Promoter = (reason: PromotionReason) => boolean;

const byThread = new Map<string, Map<string, Promoter>>();
let steerPending: ((threadId: string) => boolean) | null = null;

/** The synthetic tool result when a pending mid-turn steer skips launching a new tool call (steerfold.go steerSkippedToolOutput). */
export const STEER_SKIPPED_TOOL_OUTPUT =
    "Tool execution was skipped because the user sent a new steering message. Read the user's message first before deciding whether to run this tool.";

/** Set by the APIServer: whether a steer is already queued for the thread. */
export function setPendingSteerProbe(probe: ((threadId: string) => boolean) | null): void {
    steerPending = probe;
}

/** True when a mid-turn steering message is currently queued for `threadId`. */
export function hasPendingSteer(threadId: string | undefined): boolean {
    return Boolean(threadId && steerPending?.(threadId));
}
/** Promotes every foreground Task the thread's turn is waiting on; the ids promoted. */
export function promoteForegroundTasks(threadId: string, reason: PromotionReason = 'steer'): string[] {
    const runs = byThread.get(threadId);
    if (!runs) return [];
    const promoted: string[] = [];
    for (const [taskId, promote] of [...runs]) {
        let ok = false;
        try {
            ok = promote(reason);
        } catch (err) {
            console.warn(`[Task] promoting ${taskId} failed:`, err);
        }
        if (ok) {
            runs.delete(taskId);
            promoted.push(taskId);
        }
    }
    if (runs.size === 0) byThread.delete(threadId);
    if (promoted.length > 0) {
        const cause = reason === 'timeout' ? 'parent stream timeout' : 'a steer';
        console.log(`[Task] ${cause} moved ${promoted.length} foreground task(s) to the background on thread ${threadId}: ${promoted.join(', ')}`);
    }
    return promoted;
}

/**
 * Register a foreground wait (e.g. a running foreground Bash command) so a
 * mid-turn steer promotes it to the background immediately. Returns an
 * unregister callback.
 */
export function registerForegroundPromoter(
    threadId: string | undefined,
    id: string,
    onPromote: (reason: PromotionReason) => boolean
): () => void {
    if (!threadId) return () => {};
    let runs = byThread.get(threadId);
    if (!runs) {
        runs = new Map();
        byThread.set(threadId, runs);
    }
    runs.set(id, onPromote);
    if (steerPending?.(threadId)) {
        queueMicrotask(() => promoteForegroundTasks(threadId, 'steer'));
    }
    return () => {
        const current = byThread.get(threadId);
        if (current?.get(id) === onPromote) {
            current.delete(id);
            if (current.size === 0) byThread.delete(threadId);
        }
    };
}

export type PromotableOutcome<T> = { promoted: false; value: T } | { promoted: true; timedOut?: true };

/**
 * Waits for a foreground run, or until a steer or parent timeout promotes it.
 * `onPromote` turns the run into a background one and answers whether it did;
 * the run itself is never cancelled here. Without a thread nothing can promote it.
 */
export async function runPromotable<T>(threadId: string | undefined, taskId: string, run: Promise<T>, onPromote: () => boolean): Promise<PromotableOutcome<T>> {
    if (!threadId) return { promoted: false, value: await run };
    let resolvePromoted!: (outcome: { promoted: true; timedOut?: true }) => void;
    const promotedOutcome = new Promise<{ promoted: true; timedOut?: true }>(resolve => (resolvePromoted = resolve));
    let settled = false;
    const promote: Promoter = reason => {
        if (settled || !onPromote()) return false;
        settled = true;
        resolvePromoted(reason === 'timeout' ? { promoted: true, timedOut: true } : { promoted: true });
        return true;
    };
    let runs = byThread.get(threadId);
    if (!runs) {
        runs = new Map();
        byThread.set(threadId, runs);
    }
    runs.set(taskId, promote);
    try {
        // A steer queued before this run started is waiting on it too.
        if (steerPending?.(threadId)) promoteForegroundTasks(threadId);
        return await Promise.race([
            run.then(value => {
                settled = true;
                return { promoted: false as const, value };
            }),
            promotedOutcome,
        ]);
    } finally {
        const current = byThread.get(threadId);
        if (current?.get(taskId) === promote) {
            current.delete(taskId);
            if (current.size === 0) byThread.delete(threadId);
        }
    }
}
