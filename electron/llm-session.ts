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
 * headers with x-session-id set to sessionId, unless a header of that name
 * (any case) is already there or there is no session to name.
 */
export function withSessionHeader<H extends Record<string, string | undefined>>(headers: H | undefined, sessionId: string | null | undefined): H | undefined {
    if (!sessionId) return headers;
    if (headers && Object.keys(headers).some(k => k.toLowerCase() === SESSION_ID_HEADER && headers[k])) return headers;
    return { ...(headers ?? {}), [SESSION_ID_HEADER]: sessionId } as unknown as H;
}
