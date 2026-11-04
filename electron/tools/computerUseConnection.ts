/**
 * One connection to the computer-use daemon (`AlmaComputerUse daemon`).
 *
 * The daemon answers the requests on a connection one at a time, in the order
 * they arrive (Daemon.swift `serve()`), and the main process shares a single
 * connection between everything it asks: the phone's screen pump, the lock
 * screen poll, the window picker, the Activity Recorder. Two rules follow:
 *
 *  - A request that runs out of time is cancelled ALONE. It is usually not
 *    stuck at all, only queued behind a slow neighbour (a 3 s lock-screen poll
 *    behind a cold ScreenCaptureKit grab). Its caller hears `timeout`; its
 *    late answer is dropped when it arrives; the connection keeps serving
 *    everyone else. Destroying the shared socket here used to fail every
 *    other in-flight request with "computer-use daemon disconnected" — what
 *    the phone showed as "No picture yet" (postmortem/326).
 *
 *  - The connection is rebuilt only when the daemon is really wedged: the
 *    request at the head of its queue has been running longer than its own
 *    timeout. The requests still waiting on it are then rejected with
 *    `connection_reset` (retryable: the next call opens a fresh connection),
 *    never with the catch-all `helper_disconnected`, which is kept for the
 *    daemon itself going away.
 */

import type { Socket } from 'node:net';
import { randomBytes } from 'node:crypto';

export interface CUErrorPayload {
    code: string;
    message: string;
    hint?: string;
}

/**
 * Codes after which the same request may simply be sent again: the daemon
 * is (or will be, once respawned) able to answer it.
 *   timeout             this request ran out of time; the connection is intact
 *   connection_reset    the shared connection was rebuilt before this request was answered
 *   helper_disconnected the daemon closed the connection (exited, crashed, was replaced)
 */
export const RETRYABLE_CODES: ReadonlySet<string> = new Set(['timeout', 'connection_reset', 'helper_disconnected']);

export class ComputerUseError extends Error {
    code: string;
    hint?: string;
    constructor(payload: CUErrorPayload) {
        super(payload.message);
        this.name = 'ComputerUseError';
        this.code = payload.code;
        this.hint = payload.hint;
    }

    /** Sending the same request again may well succeed. */
    get retryable(): boolean {
        return RETRYABLE_CODES.has(this.code);
    }
}

export function isRetryableComputerUseError(e: unknown): e is ComputerUseError {
    return e instanceof ComputerUseError && e.retryable;
}

export interface WireEvent {
    evt: true;
    topic: string;
    payload: unknown;
}

interface WireResponse {
    id: string;
    ok: boolean;
    data?: unknown;
    error?: CUErrorPayload;
}

export interface RequestOptions {
    timeoutMs: number;
    /** Cancels this request alone (the caller went away). */
    signal?: AbortSignal;
}

interface Waiter {
    cmd: string;
    resolve: (v: unknown) => void;
    reject: (e: Error) => void;
    abort: AbortController;
}

/** A request written to the socket and not yet answered — awaited or abandoned. */
interface Sent {
    id: string;
    cmd: string;
    timeoutMs: number;
}

export interface DaemonConnectionHandlers {
    onEvent?: (evt: WireEvent) => void;
    /** The socket closed: the daemon went away, or this side reset/closed it. */
    onClose?: () => void;
    log?: (line: string) => void;
}

export class DaemonConnection {
    private readonly waiters = new Map<string, Waiter>();
    /** The daemon's queue for this connection, in the order it will answer. */
    private readonly sent: Sent[] = [];
    private headTimer: NodeJS.Timeout | null = null;
    private readBuffer = Buffer.alloc(0);
    private closedWith: CUErrorPayload | null = null;
    private closeNotified = false;

    constructor(
        readonly socket: Socket,
        private readonly handlers: DaemonConnectionHandlers = {}
    ) {
        socket.on('data', chunk => this.onData(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)));
        socket.on('close', () => this.onSocketClose());
        socket.on('error', () => {
            // `close` follows; the cleanup happens there.
        });
    }

    /** New requests may go out on this connection. */
    get usable(): boolean {
        return this.closedWith === null && !this.socket.destroyed;
    }

    /** Requests written and not yet answered (abandoned ones included). */
    get queued(): number {
        return this.sent.length;
    }

    request(cmd: string, args: object, opts: RequestOptions): Promise<unknown> {
        if (!this.usable) {
            return Promise.reject(new ComputerUseError(this.closedWith ?? { code: 'helper_disconnected', message: 'computer-use daemon disconnected.' }));
        }
        if (opts.signal?.aborted) {
            return Promise.reject(new ComputerUseError({ code: 'aborted', message: `computer-use ${cmd} was cancelled` }));
        }
        return new Promise((resolve, reject) => {
            const id = randomBytes(8).toString('hex');
            const abort = new AbortController();
            const waiter: Waiter = { cmd, resolve, reject, abort };

            // Request-level cancellation: a timeout or the caller's signal
            // settles THIS request and nothing else. The daemon still answers
            // it eventually; that answer finds no waiter and is dropped.
            const timer = setTimeout(
                () =>
                    abort.abort(
                        new ComputerUseError({
                            code: 'timeout',
                            message: `computer-use ${cmd} timed out after ${opts.timeoutMs}ms`,
                        })
                    ),
                opts.timeoutMs
            );
            const onCallerAbort = () => abort.abort(new ComputerUseError({ code: 'aborted', message: `computer-use ${cmd} was cancelled` }));
            opts.signal?.addEventListener('abort', onCallerAbort, { once: true });
            abort.signal.addEventListener(
                'abort',
                () => {
                    clearTimeout(timer);
                    opts.signal?.removeEventListener('abort', onCallerAbort);
                    if (this.waiters.get(id) !== waiter) return;
                    this.waiters.delete(id);
                    reject(abort.signal.reason as Error);
                },
                { once: true }
            );

            this.waiters.set(id, waiter);
            this.sent.push({ id, cmd, timeoutMs: opts.timeoutMs });
            if (this.sent.length === 1) this.armHeadWatchdog();
            try {
                this.socket.write(JSON.stringify({ id, cmd, args }) + '\n');
            } catch (err) {
                this.forget(id);
                abort.abort(err as Error);
            }
        });
    }

    /**
     * Close this connection; every waiting request is rejected with `reason`
     * (the daemon is being stopped, replaced, or this connection is wedged).
     */
    close(reason: CUErrorPayload = { code: 'helper_stopped', message: 'daemon stopped.' }): void {
        if (this.closedWith) return;
        this.closedWith = reason;
        this.clearHeadWatchdog();
        const head = this.sent[0]?.id;
        for (const [id, w] of this.waiters) {
            // The request the daemon is stuck on ran out of its own time; the
            // ones behind it were only waiting their turn.
            const payload = reason.code === 'connection_reset' && id === head ? { code: 'timeout', message: `computer-use ${w.cmd} timed out` } : reason;
            w.abort.abort(new ComputerUseError(payload));
        }
        this.waiters.clear();
        this.sent.length = 0;
        try {
            this.socket.destroy();
        } catch {
            // already gone
        }
    }

    // ---- internals ----

    /**
     * The daemon works on the head of the queue. If that one request is still
     * unanswered after its own timeout the daemon is stuck inside it (a
     * ScreenCaptureKit capture that never returns), and everything behind it
     * on this connection would wait forever: only then is the connection
     * rebuilt.
     */
    private armHeadWatchdog() {
        this.clearHeadWatchdog();
        const head = this.sent[0];
        if (!head || this.closedWith) return;
        this.headTimer = setTimeout(() => {
            this.headTimer = null;
            if (this.sent[0] !== head || this.closedWith) return;
            this.handlers.log?.(
                `[computer-use] ${head.cmd} still running after ${head.timeoutMs}ms; resetting the connection (${this.sent.length - 1} queued behind it)`
            );
            this.close({
                code: 'connection_reset',
                message: `computer-use connection was reset: the helper did not finish ${head.cmd} within ${head.timeoutMs}ms`,
            });
        }, head.timeoutMs);
    }

    private clearHeadWatchdog() {
        if (this.headTimer) clearTimeout(this.headTimer);
        this.headTimer = null;
    }

    private forget(id: string) {
        const i = this.sent.findIndex(s => s.id === id);
        if (i < 0) return;
        this.sent.splice(i, 1);
        if (i === 0) this.armHeadWatchdog();
    }

    private onData(chunk: Buffer) {
        this.readBuffer = Buffer.concat([this.readBuffer, chunk]);
        let nl = this.readBuffer.indexOf(0x0a);
        while (nl !== -1) {
            const line = this.readBuffer.subarray(0, nl);
            this.readBuffer = this.readBuffer.subarray(nl + 1);
            if (line.length) this.handleLine(line);
            nl = this.readBuffer.indexOf(0x0a);
        }
    }

    private handleLine(line: Buffer) {
        const text = line.toString('utf8');
        // Server-push events carry `evt:true` — no `id` correlation.
        if (text.includes('"evt":true')) {
            let evt: WireEvent;
            try {
                evt = JSON.parse(text) as WireEvent;
            } catch {
                return;
            }
            if (evt.evt === true) {
                this.handlers.onEvent?.(evt);
                return;
            }
        }
        let resp: WireResponse;
        try {
            resp = JSON.parse(text) as WireResponse;
        } catch {
            return;
        }
        if (typeof resp.id !== 'string') return;
        this.forget(resp.id);
        const w = this.waiters.get(resp.id);
        if (!w) return; // timed out or cancelled earlier: the late answer is dropped
        this.waiters.delete(resp.id);
        if (resp.ok) w.resolve(resp.data);
        else w.reject(new ComputerUseError(resp.error ?? { code: 'internal', message: 'unknown error' }));
        // Release the timer and the caller's signal listener (the waiter is
        // already gone, so the abort handler only cleans up).
        w.abort.abort(new Error('settled'));
    }

    private onSocketClose() {
        if (!this.closedWith) {
            this.closedWith = { code: 'helper_disconnected', message: 'computer-use daemon disconnected.' };
            this.clearHeadWatchdog();
            for (const w of this.waiters.values()) w.abort.abort(new ComputerUseError(this.closedWith));
            this.waiters.clear();
            this.sent.length = 0;
        }
        if (this.closeNotified) return;
        this.closeNotified = true;
        this.handlers.onClose?.();
    }
}
