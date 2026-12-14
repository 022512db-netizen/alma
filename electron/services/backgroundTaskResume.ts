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
    /** Optional elapsed runtime in milliseconds (for human-readable completion lines). */
    durationMs?: number;
    /**
     * True when the model has already read the task's ENTIRE output (read
     * watermark == final output length) before it finished. On its own this
     * does NOT suppress the resume — a natural exit is always news (the model
     * that polled saw "running") — but combined with `killed` it marks a
     * completion that carries nothing: our own kill of a task whose every
     * byte was already seen.
     */
    fullyRead?: boolean;
    /**
     * The task did not exit on its own — it was killed by timeout or signal.
     * Combined with fullyRead, such a "failure" carries no new information
     * either: the model saw every byte the task ever printed, and the exit
     * status is an artifact of the kill, not a program result (the classic
     * case: a malformed command hangs, gets auto-backgrounded, the model
     * works around it in-turn, and the zombie's eventual timeout-kill would
     * otherwise wake the thread hours later).
     */
    killed?: boolean;
}

type Handler = (completion: BackgroundCompletion) => void;
type ConsumedHandler = (id: string) => void;

let handler: Handler | null = null;
let consumedHandler: ConsumedHandler | null = null;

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

/** Registered by the APIServer; cleared on shutdown. */
export function setBackgroundConsumedHandler(h: ConsumedHandler | null): void {
    consumedHandler = h;
}

/**
 * Called by TaskOutput / BashOutput when the model reads a background task's FINAL
 * (terminal) output during a turn. Lets the resume bridge drop a pending — or
 * suppress a slightly-later-arriving — completion, so a task the model already saw
 * in-turn does not trigger a redundant, empty resume turn. No-op if unregistered.
 */
export function notifyBackgroundTaskConsumed(id: string): void {
    if (!consumedHandler || !id) return;
    try {
        consumedHandler(id);
    } catch (err) {
        console.error('[BackgroundResume] consumed handler threw:', err);
    }
}
