/**
 * Fetch a JSON document with ONE deadline covering headers, body and parse.
 *
 * `networkFetch`'s own timer only guards the wait for response headers (by
 * design: a streaming LLM body must never be cut by it), and once headers
 * arrive it also stops forwarding the caller's abort signal. So a plain
 * `setTimeout(() => controller.abort())` around `fetch()` + `await res.json()`
 * does NOT bound the body read: a connection that delivers headers and then
 * stalls (a TUN proxy coming up mid-transfer, a half-dead socket) leaves
 * `res.json()` pending forever. Anything that caches the promise as "inflight"
 * then never settles, and every awaiting caller hangs with it.
 *
 * This helper races the whole operation against a deadline, aborts what it
 * can, cancels the body, and always settles within `timeoutMs`.
 */
export class FetchDeadlineError extends Error {
    constructor(label: string, timeoutMs: number) {
        super(`${label}: no complete response within ${Math.round(timeoutMs / 1000)}s`);
        this.name = 'FetchDeadlineError';
    }
}

export async function fetchJsonWithDeadline<T = unknown>(
    fetchImpl: typeof fetch,
    url: string,
    init: RequestInit,
    timeoutMs: number,
    label: string = url
): Promise<T> {
    const controller = new AbortController();
    let response: Response | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;

    const deadline = new Promise<never>((_, reject) => {
        timer = setTimeout(() => {
            const error = new FetchDeadlineError(label, timeoutMs);
            controller.abort(error);
            // Best effort: release the socket. Cancelling a body that json() has
            // locked rejects, which is fine — the race below already settled.
            try {
                response?.body?.cancel(error).catch(() => undefined);
            } catch {
                // ignore
            }
            reject(error);
        }, timeoutMs);
    });

    const work = (async () => {
        response = await fetchImpl(url, { ...init, signal: controller.signal });
        if (!response.ok) {
            response.body?.cancel().catch(() => undefined);
            throw new Error(`HTTP ${response.status}${response.statusText ? `: ${response.statusText}` : ''}`);
        }
        return (await response.json()) as T;
    })();
    // If the deadline wins, `work` may reject (or never settle) later; keep that
    // from surfacing as an unhandled rejection.
    work.catch(() => undefined);

    try {
        return await Promise.race([work, deadline]);
    } finally {
        if (timer) clearTimeout(timer);
    }
}
