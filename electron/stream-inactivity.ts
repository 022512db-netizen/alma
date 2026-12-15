import { eventLoopBlockedMsSince, startEventLoopLagMonitor } from './eventLoopLag';
import { afterActive, type UserWaitState } from './user-wait';

/** Default whole-turn backstop while a tool runs with no stream output. */
export const DEFAULT_TOOL_EXECUTION_TIMEOUT_MS = 10 * 60 * 1000;

/** Extra watchdog windows granted while this process's own event loop is what stalled the stream. */
export const LOCAL_STALL_REARMS = 3;

/**
 * Mutable ref for external callers to reset or signal the inactivity watchdog.
 */
export interface InactivityTimerResetRef {
    current: (() => void) | null;
}

export interface InactivityTimeoutOptions<T> {
    /** Allow external callers (SSE model output, subagent/bash streaming) to reset the main timer */
    externalResetRef?: InactivityTimerResetRef;
    /**
     * Triggered ONLY when the transport emits an explicit keepalive SSE line
     * (`: keepalive`, `ping`, `keepalive`, `heartbeat`, or repeated `response.in_progress`).
     *
     * Never resets the main `timeoutMs` timer (so a hung upstream behind a
     * keepalive-emitting gateway still times out at `timeoutMs`, preserving 0140dcd95).
     * Instead, once a keepalive has been observed on the current stream, it arms/refreshes
     * the shorter `chattyTransportTimeoutMs` dead-socket timer so total wire silence
     * (neither model data nor keepalives) is caught quickly without ever slashing `timeoutMs`
     * on normal model output lines.
     */
    externalKeepaliveRef?: InactivityTimerResetRef;
    /**
     * Triggered at the start of a new LLM step/request (`prepareStep`): clears
     * per-request keepalive state so the new request keeps the full `timeoutMs`
     * budget until its own stream sends keepalives, then resets the main timer.
     */
    externalStepResetRef?: InactivityTimerResetRef;
    /**
     * Return true when the timer should be paused (e.g. during tool execution).
     * During tool execution, the timer switches to a longer tool-execution timeout
     * instead of the normal streaming timeout.
     */
    shouldPauseTimer?: (item: T) => boolean;
    /**
     * Timeout (ms) used during tool execution. Defaults to DEFAULT_TOOL_EXECUTION_TIMEOUT_MS.
     */
    toolTimeoutMs?: number;
    /**
     * When the timer fires and aborts, the reason it chose ('inactivity_timeout' or
     * 'tool_execution_timeout') is written here so the trace can record WHY a turn
     * was aborted instead of the bare 'unrecorded' sentinel.
     */
    abortReasonRef?: { current: string | null };
    /**
     * Shorter dead-socket timeout (ms) used ONLY when the current stream has
     * actively sent keepalive lines (`externalKeepaliveRef`) and then even
     * keepalives + data both go completely silent on the wire.
     */
    chattyTransportTimeoutMs?: number;
    /**
     * The thread's waits on its user (an approval card): not silence, so
     * the timer counts active time only (user-wait.ts afterActive).
     */
    userWait?: () => UserWaitState;
    /**
     * Called right before abortController.abort() when the inactivity timer
     * fires, so foreground tasks can be promoted to background without aborting.
     */
    onTimeout?: (duringTool: boolean) => void;
}

/**
 * The watchdog's error. Its `message` stays the bare sentinel because several
 * sites compare it with `===`; the threshold that fired travels in fields so
 * the user-facing error can say "no data for 60s" instead of "timed out".
 */
export class StreamInactivityTimeoutError extends Error {
    constructor(
        public readonly thresholdMs: number,
        public readonly reason: string,
        public readonly duringTool: boolean,
        /** Alma's own event loop was blocked for most of the window: the provider was not the silent one. */
        public readonly localStall = false
    ) {
        super('STREAM_INACTIVITY_TIMEOUT');
        this.name = 'StreamInactivityTimeoutError';
    }
}

/**
 * Wraps an async iterable with a two-tier inactivity watchdog:
 * 1. Main timer (`timeoutMs` while streaming, `toolTimeoutMs` during tool execution):
 *    reset by UI yields, step starts, and non-keepalive model output SSE lines;
 *    never reset by keepalives.
 * 2. Dead-socket keepalive timer (`chattyTransportTimeoutMs`, when `< timeoutMs`):
 *    armed ONLY after an explicit transport keepalive arrives on the current stream,
 *    refreshed by both keepalives and model output, disarmed during tool execution
 *    and at step boundaries. Fires only on total wire silence.
 */
export async function* withInactivityTimeout<T>(
    source: AsyncIterable<T>,
    timeoutMs: number,
    abortController: AbortController,
    label: string,
    options?: InactivityTimeoutOptions<T>
): AsyncGenerator<T> {
    let timer: (() => void) | null = null;
    let keepaliveTimer: (() => void) | null = null;
    let sawKeepalive = false;
    let timedOut = false;
    let firedDuringTool = false;
    let inToolExecution = false;
    const toolTimeout = options?.toolTimeoutMs ?? DEFAULT_TOOL_EXECUTION_TIMEOUT_MS;

    let interruptResolve!: () => void;
    const interrupted = new Promise<void>(resolve => {
        interruptResolve = resolve;
    });
    const onExternalAbort = () => interruptResolve();
    abortController.signal.addEventListener('abort', onExternalAbort, { once: true });

    const clearTimer = () => {
        if (timer) {
            timer();
            timer = null;
        }
    };

    const clearKeepaliveTimer = () => {
        if (keepaliveTimer) {
            keepaliveTimer();
            keepaliveTimer = null;
        }
    };

    // What the watchdog was armed with when it fired, for the error it throws.
    const lastArmed = { ms: timeoutMs, reason: '' };
    let localStall = false;
    let localStallRearms = 0;
    startEventLoopLagMonitor();

    const triggerTimeout = (ms: number, reason: string, duringTool: boolean) => {
        if (timedOut) return;
        timedOut = true;
        firedDuringTool = duringTool;
        clearTimer();
        clearKeepaliveTimer();
        lastArmed.ms = ms;
        lastArmed.reason = reason;
        if (options?.abortReasonRef) {
            options.abortReasonRef.current = duringTool ? 'tool_execution_timeout' : 'inactivity_timeout';
        }
        console.error(`[StreamTimeout] ${label}: ${reason} (${ms}ms), aborting stream`);
        if (options?.onTimeout) {
            try {
                options.onTimeout(duringTool);
            } catch (err) {
                console.warn(`[StreamTimeout] ${label}: onTimeout callback failed:`, err);
            }
        }
        abortController.abort();
        interruptResolve();
    };

    const startTimer = (ms: number, reason: string) => {
        clearTimer();
        if (timedOut || ms <= 0) return;
        lastArmed.ms = ms;
        lastArmed.reason = reason;
        const armedAt = Date.now();
        timer = afterActive(ms, options?.userWait, () => {
            if (timedOut) return;
            // Blocked for most of the window, this process could not read
            // what the provider sent: give it another window rather than
            // blame the provider, a few times, then say whose stall it was.
            const blocked = eventLoopBlockedMsSince(armedAt);
            if (blocked >= ms / 2) {
                if (localStallRearms < LOCAL_STALL_REARMS) {
                    localStallRearms++;
                    console.warn(
                        `[StreamTimeout] ${label}: the event loop was blocked ${Math.round(blocked)}ms of the ${ms}ms window — Alma was too busy to read the stream; waiting another window (${localStallRearms}/${LOCAL_STALL_REARMS})`
                    );
                    startTimer(ms, reason);
                    return;
                }
                localStall = true;
            }
            triggerTimeout(ms, reason, inToolExecution);
        });
    };

    const armKeepaliveTimer = () => {
        clearKeepaliveTimer();
        if (timedOut || inToolExecution || !sawKeepalive) return;
        const chatty = options?.chattyTransportTimeoutMs;
        if (chatty === undefined || chatty <= 0 || timeoutMs <= 0 || chatty >= timeoutMs) return;
        const reason = `No LLM streaming data or keepalives for ${chatty}ms on a transport that had been sending keepalives (treating as a dead stream rather than a slow one)`;
        const armedAt = Date.now();
        keepaliveTimer = afterActive(chatty, options?.userWait, () => {
            if (timedOut || inToolExecution) return;
            const blocked = eventLoopBlockedMsSince(armedAt);
            if (blocked >= chatty / 2) {
                if (localStallRearms < LOCAL_STALL_REARMS) {
                    localStallRearms++;
                    console.warn(
                        `[StreamTimeout] ${label}: the event loop was blocked ${Math.round(blocked)}ms of the ${chatty}ms window — Alma was too busy to read the stream; waiting another window (${localStallRearms}/${LOCAL_STALL_REARMS})`
                    );
                    armKeepaliveTimer();
                    return;
                }
                localStall = true;
            }
            triggerTimeout(chatty, reason, false);
        });
    };

    const resetTimer = () => {
        if (timedOut) return;
        // Main timer always uses toolTimeout (while executing a tool) or full timeoutMs.
        const activeTimeout = inToolExecution ? toolTimeout : timeoutMs;
        const reason = inToolExecution ? `Tool execution produced no output for ${toolTimeout}ms` : `No LLM streaming data for ${timeoutMs}ms`;
        startTimer(activeTimeout, reason);
        // Real model output also proves the wire is alive: refresh the dead-socket
        // keepalive timer if this stream has already been sending keepalives, without
        // ever arming it from data alone.
        if (inToolExecution) {
            clearKeepaliveTimer();
        } else if (sawKeepalive) {
            armKeepaliveTimer();
        }
    };

    const onKeepalive = () => {
        if (timedOut || inToolExecution) return;
        sawKeepalive = true;
        armKeepaliveTimer();
    };

    const resetStep = () => {
        if (timedOut) return;
        sawKeepalive = false;
        clearKeepaliveTimer();
        resetTimer();
    };

    const enterToolExecution = () => {
        if (!inToolExecution) {
            inToolExecution = true;
            sawKeepalive = false;
            clearKeepaliveTimer();
            // Switch to the longer tool-execution timeout
            resetTimer();
        }
    };

    const exitToolExecution = () => {
        if (inToolExecution) {
            inToolExecution = false;
            // Switch back to the normal streaming timeout
            resetTimer();
        }
    };

    // Expose external refs for SSE model output, SSE keepalives, step boundaries,
    // and subagent/bash streaming.
    if (options?.externalResetRef) {
        options.externalResetRef.current = () => {
            resetTimer();
        };
    }
    if (options?.externalKeepaliveRef) {
        options.externalKeepaliveRef.current = () => {
            onKeepalive();
        };
    }
    if (options?.externalStepResetRef) {
        options.externalStepResetRef.current = () => {
            resetStep();
        };
    }

    const iterator = source[Symbol.asyncIterator]();
    try {
        resetTimer();
        while (true) {
            const nextPromise = iterator.next();
            const winner = await Promise.race([
                nextPromise.then(result => ({ kind: 'next' as const, result })),
                interrupted.then(() => ({ kind: 'interrupted' as const })),
            ]);

            if (winner.kind === 'interrupted' || timedOut) {
                // The abandoned next() may settle (or reject) much later once the
                // wedged source finally dies — swallow it so it can't surface as
                // an unhandled rejection.
                nextPromise.catch(() => {});
                // Ask the source to close, but DO NOT await it — a wedged source
                // may never settle, and waiting on it would recreate the hang.
                try {
                    void Promise.resolve(iterator.return?.(undefined as never)).catch(() => {});
                } catch {
                    /* source cleanup is best-effort */
                }
                break;
            }

            if (winner.result.done) break;
            const item = winner.result.value;

            // Switch between streaming timeout and tool-execution timeout
            if (options?.shouldPauseTimer?.(item)) {
                enterToolExecution();
            } else {
                exitToolExecution();
            }

            // Reset timer AFTER every yield — the for-await gap measures time waiting
            // for the next UIMessage.
            resetTimer();

            yield item;
        }
    } finally {
        clearTimer();
        clearKeepaliveTimer();
        abortController.signal.removeEventListener('abort', onExternalAbort);
        if (options?.externalResetRef) {
            options.externalResetRef.current = null;
        }
        if (options?.externalKeepaliveRef) {
            options.externalKeepaliveRef.current = null;
        }
        if (options?.externalStepResetRef) {
            options.externalStepResetRef.current = null;
        }
    }

    if (timedOut) {
        throw new StreamInactivityTimeoutError(lastArmed.ms, lastArmed.reason, firedDuringTool, localStall);
    }
}
