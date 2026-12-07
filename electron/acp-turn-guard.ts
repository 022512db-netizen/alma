/**
 * Stop means stop: carrying an abort through to the ACP agent.
 *
 * acp-ai-provider's doStream ignores `options.abortSignal`. When the AI SDK
 * aborts, it cancels the stream, whose `cancel()` calls the model's
 * `cleanup()` — a no-op under `persistSession: true`. So a Stop in Alma
 * showed "Stopped" while the agent's prompt turn kept running: codex went on
 * for ~30 minutes issuing `alma herdr answer/send` (Discord: jplay0647).
 *
 * This wraps the language model so that:
 *   - an abort sends ACP `session/cancel` for the in-flight prompt;
 *   - if the agent has not ended that prompt within a grace period, the
 *     owner is told (`onCancelIgnored`) and kills the agent;
 *   - the owner learns when a prompt starts and settles, which is what the
 *     idle reaper in acp-session-manager keys on.
 *
 * Prompts are observed by patching `connection.prompt`; the connection is
 * created lazily by `connectClient()`, so the wrapper connects first (the
 * library's own doStream does the same, and `connectClient` is idempotent).
 */

import { type AcpModelUsage, acpContextUsed, acpPromptUsage, acpUsageIsEmpty, withContextUsed } from './acp-usage';

export interface AcpTurnHooks {
    onPromptStart?: () => void;
    onPromptSettled?: () => void;
    /**
     * Stop was pressed on a prompt in flight (session/cancel just went out).
     * session/cancel ends the agent's turn but not the command it is running,
     * so the owner kills that (acp-turn-processes.ts).
     */
    onCancel?: () => void;
    /** The agent did not end the prompt within the grace after session/cancel. */
    onCancelIgnored?: () => void;
    log?: (message: string) => void;
}

export interface AcpTurnGuardOptions {
    /** How long the agent gets to end a cancelled prompt before onCancelIgnored. */
    cancelGraceMs?: number;
}

interface AcpConnectionLike {
    prompt: (params: { sessionId?: string | null; [key: string]: unknown }) => Promise<unknown>;
    cancel?: (params: { sessionId: string }) => Promise<void> | void;
}

interface AcpModelLike {
    doStream: (options: { abortSignal?: AbortSignal; [key: string]: unknown }) => Promise<unknown>;
    connectClient?: () => Promise<void>;
    connection?: AcpConnectionLike | null;
}

interface InflightPrompt {
    promise: Promise<unknown>;
    connection: AcpConnectionLike;
    sessionId: string | null | undefined;
    settled: boolean;
    detachAbort?: () => void;
    /** Where this prompt's usage goes (null: no doStream asked for it). */
    usageSlot: UsageSlot | null;
}

interface GuardState {
    hooks: AcpTurnHooks;
    graceMs: number;
    inflight: InflightPrompt | null;
    /** Abort wiring of the doStream that is about to call prompt(). */
    pending: { signal: AbortSignal } | null;
    /** Where the doStream that is about to call prompt() wants its usage. */
    pendingUsage: UsageSlot | null;
}

interface UsageSlot {
    usage?: AcpModelUsage;
    /** The agent's latest `usage_update.used` during the prompt. */
    contextUsed?: number;
}

const GUARD = Symbol.for('alma.acpTurnGuard');
const PATCHED = Symbol.for('alma.acpTurnGuard.prompt');

export const DEFAULT_CANCEL_GRACE_MS = 10_000;

function stateOf(model: unknown): GuardState | undefined {
    return (model as Record<symbol, GuardState> | null)?.[GUARD];
}

/** True while the model has a prompt turn the agent has not ended. */
export function hasInflightAcpPrompt(model: unknown): boolean {
    const s = stateOf(model);
    return !!s?.inflight && !s.inflight.settled;
}

/**
 * Send ACP `session/cancel` for the model's in-flight prompt and arm the
 * grace timer. Returns false when nothing was in flight.
 */
export function cancelAcpPrompt(model: unknown): boolean {
    const s = stateOf(model);
    const inflight = s?.inflight;
    if (!s || !inflight || inflight.settled) return false;
    const { hooks, graceMs } = s;
    if (inflight.sessionId && typeof inflight.connection.cancel === 'function') {
        hooks.log?.(`[ACP] Abort → session/cancel ${inflight.sessionId}`);
        try {
            void Promise.resolve(inflight.connection.cancel({ sessionId: inflight.sessionId })).catch(() => {});
        } catch {
            // The connection may already be gone; the grace timer still decides.
        }
    }
    try {
        hooks.onCancel?.();
    } catch {
        // Killing the turn's commands is best-effort; the cancel itself stands.
    }
    if (graceMs > 0) {
        const timer = setTimeout(() => {
            if (!inflight.settled) {
                hooks.log?.(`[ACP] Agent did not end the cancelled prompt within ${graceMs}ms`);
                hooks.onCancelIgnored?.();
            }
        }, graceMs);
        timer.unref?.();
    }
    return true;
}

function patchConnection(model: AcpModelLike, state: GuardState): void {
    const connection = model.connection as (AcpConnectionLike & { [PATCHED]?: boolean }) | null | undefined;
    if (!connection || typeof connection.prompt !== 'function' || connection[PATCHED]) return;
    connection[PATCHED] = true;
    const original = connection.prompt.bind(connection);
    connection.prompt = params => {
        let promise: Promise<unknown>;
        try {
            promise = Promise.resolve(original(params));
        } catch (err) {
            promise = Promise.reject(err);
        }
        const usageSlot = state.pendingUsage;
        state.pendingUsage = null;
        const entry: InflightPrompt = { promise, connection, sessionId: params?.sessionId, settled: false, usageSlot };
        const pending = state.pending;
        state.pending = null;
        state.inflight = entry;
        // Registered before the provider awaits this promise, so the usage is
        // in the slot when the provider enqueues its (countless) finish.
        if (usageSlot) {
            promise.then(
                response => {
                    usageSlot.usage = withContextUsed(acpPromptUsage(response), usageSlot.contextUsed);
                },
                () => {}
            );
        }
        if (pending) {
            const onAbort = () => cancelAcpPrompt(model);
            pending.signal.addEventListener('abort', onAbort, { once: true });
            entry.detachAbort = () => pending.signal.removeEventListener('abort', onAbort);
            // Aborted before the prompt went out: cancel it as soon as it exists.
            if (pending.signal.aborted) queueMicrotask(onAbort);
        }
        try {
            state.hooks.onPromptStart?.();
        } catch {
            /* bookkeeping must not break the turn */
        }
        const settle = () => {
            entry.settled = true;
            entry.detachAbort?.();
            if (state.inflight === entry) state.inflight = null;
            try {
                state.hooks.onPromptSettled?.();
            } catch {
                /* bookkeeping must not break the turn */
            }
        };
        promise.then(settle, settle);
        return promise;
    };
}

/**
 * A session/update reached the client: an in-flight prompt keeps the agent's
 * latest `usage_update.used` for its finish (acp-usage.ts withContextUsed).
 * Updates of another session (a subagent's) are not this prompt's context.
 */
export function noteAcpSessionUpdate(model: unknown, params: { sessionId?: unknown; update?: unknown } | null | undefined): void {
    const inflight = stateOf(model)?.inflight;
    if (!inflight || inflight.settled || !inflight.usageSlot) return;
    if (typeof params?.sessionId === 'string' && inflight.sessionId && params.sessionId !== inflight.sessionId) return;
    const used = acpContextUsed(params?.update);
    if (used !== undefined) inflight.usageSlot.contextUsed = used;
}

/**
 * The provider ends a turn with every token count undefined; fill its finish
 * with the usage the agent's PromptResponse reported (Discord: Xmegz).
 */
function withPromptUsage(result: unknown, slot: UsageSlot): unknown {
    const r = result as { stream?: unknown } | null;
    if (!r || typeof ReadableStream === 'undefined' || !(r.stream instanceof ReadableStream)) return result;
    const stream = (r.stream as ReadableStream<unknown>).pipeThrough(
        new TransformStream<unknown, unknown>({
            transform(part, controller) {
                const p = part as { type?: string; usage?: unknown } | null;
                if (p?.type === 'finish' && slot.usage && acpUsageIsEmpty(p.usage)) {
                    controller.enqueue({ ...p, usage: slot.usage });
                    return;
                }
                controller.enqueue(part);
            },
        })
    );
    return { ...r, stream };
}

/**
 * Wrap an ACP language model so aborts reach the agent. Idempotent: a model
 * is wrapped once; a later call only replaces the hooks.
 */
export function guardAcpModel(model: unknown, hooks: AcpTurnHooks, options: AcpTurnGuardOptions = {}): boolean {
    const m = model as (AcpModelLike & { [GUARD]?: GuardState }) | null;
    if (!m || typeof m.doStream !== 'function') return false;
    const graceMs = options.cancelGraceMs ?? DEFAULT_CANCEL_GRACE_MS;
    const existing = m[GUARD];
    if (existing) {
        existing.hooks = hooks;
        existing.graceMs = graceMs;
        return true;
    }
    const state: GuardState = { hooks, graceMs, inflight: null, pending: null, pendingUsage: null };
    m[GUARD] = state;
    const originalDoStream = m.doStream.bind(m);
    m.doStream = async callOptions => {
        // Connect first so this turn's prompt() goes through the patched connection
        // (the connection is new after every forceCleanup).
        if (typeof m.connectClient === 'function') await m.connectClient();
        patchConnection(m, state);
        const signal = callOptions?.abortSignal;
        state.pending = signal ? { signal } : null;
        const usageSlot: UsageSlot = {};
        state.pendingUsage = usageSlot;
        let result: unknown;
        try {
            result = await originalDoStream(callOptions);
        } finally {
            // Only the prompt() of this doStream may claim it.
            state.pending = null;
            state.pendingUsage = null;
        }
        return withPromptUsage(result, usageSlot);
    };
    return true;
}
