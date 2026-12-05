import { AsyncLocalStorage } from 'node:async_hooks';

/**
 * The chat a model call belongs to, carried through a turn's async work so
 * the calls a turn makes on the side (tool / skill / memory analysis,
 * suggestions, titles) name the same conversation as its main request.
 * Gateways that group calls by session (Magpie) otherwise file each side
 * call under an anonymous id of its own ("magpie-4a…" with no title).
 */
const store = new AsyncLocalStorage<string>();

export const SESSION_ID_HEADER = 'x-session-id';

/** Run fn with threadId as the chat of every model call it makes. */
export function runInLlmSession<T>(threadId: string | null | undefined, fn: () => T): T {
    return threadId ? store.run(threadId, fn) : fn();
}

export function currentLlmSession(): string | undefined {
    return store.getStore();
}

/**
 * A subagent run's own x-session-id: the chat that started it, then the run
 * (the task id, so a resumed task keeps it). Its calls used to name the
 * parent chat, so a gateway that keeps a session on one account once its
 * cache is warm (Magpie with account rotation) sent every concurrent
 * subagent of a chat through the same account; with an id of its own each
 * run gets an account picked for it and keeps its own cache (Discord: Swann).
 */
export function subagentSessionId(parentThreadId: string | null | undefined, runId: string): string {
    return parentThreadId ? `${parentThreadId}:subagent:${runId}` : `subagent:${runId}`;
}

/**
 * headers with x-session-id set to sessionId, unless a header of that name
 * (any case) is already there or there is no session to name.
 */
export function withSessionHeader<H extends Record<string, string | undefined>>(headers: H | undefined, sessionId: string | null | undefined): H | undefined {
    if (!sessionId) return headers;
    if (headers && Object.keys(headers).some(k => k.toLowerCase() === SESSION_ID_HEADER && headers[k])) return headers;
    return { ...(headers ?? {}), [SESSION_ID_HEADER]: sessionId } as unknown as H;
}

/**
 * The chat a Go→Node bridge call works for, read from its body: threadId, or
 * the parentThreadId / nested req.threadId some calls carry instead.
 */
export function goCallSession(body: unknown): string | undefined {
    if (!body || typeof body !== 'object') return undefined;
    const b = body as Record<string, unknown>;
    const req = b.req && typeof b.req === 'object' ? (b.req as Record<string, unknown>) : undefined;
    for (const v of [b.threadId, b.parentThreadId, req?.threadId, req?.parentThreadId]) {
        if (typeof v === 'string' && v) return v;
    }
    return undefined;
}
