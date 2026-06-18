/**
 * Background-task → turn-resume bridge.
 *
 * A background task (a `run_in_background` bash shell, or an auto-promoted
 * long-running foreground command) can finish AFTER the turn that launched it has
 * already ended. Without a signal its result just sits in the shell registry and
 * the overall task stalls — the model never sees the output, so it never carries
 * the work to completion.
 *
 * shellManager calls `notifyBackgroundTaskComplete()` when such a shell finalizes.
 * The APIServer registers a handler that, once the thread is idle (no active
 * generation), injects a continuation message so the model retrieves the output
 * (BashOutput / TaskOutput) and finishes the task. Completions that arrive while
 * the thread is still generating are deferred until the turn ends — an idle-thread
 * check naturally distinguishes a background task that outlived its turn from a
 * foreground one the active turn is already awaiting.
 *
 * Background subagents use `taskManager.onTaskCompletion` directly (it already has
 * a listener system); this hub exists because background shells do not.
 */

export interface BackgroundCompletion {
    /** Thread that launched the background task and should be resumed. */
    threadId: string;
    kind: 'shell' | 'agent';
    /** Registry id, surfaced to the model so it can fetch the full output. */
    id: string;
    /** Short human label (command snippet / agent description). */
    label: string;
    /** Whether the task finished successfully (exit 0 / agent success). */
    ok: boolean;
    /** Optional brief tail of output for the nudge. */
    summary?: string;
}

type Handler = (completion: BackgroundCompletion) => void;

let handler: Handler | null = null;

/** Registered by the APIServer; cleared on shutdown. */
export function setBackgroundResumeHandler(h: Handler | null): void {
    handler = h;
}

/** Called by shellManager when a background shell finalizes. No-op if unregistered. */
export function notifyBackgroundTaskComplete(completion: BackgroundCompletion): void {
    if (!handler) return;
    try {
        handler(completion);
    } catch (err) {
        console.error('[BackgroundResume] handler threw:', err);
    }
}
