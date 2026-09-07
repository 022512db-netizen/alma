export const DEFAULT_API_REQUEST_TIMEOUT_MS = 30_000;
export const DEFAULT_RENDERER_FETCH_TIMEOUT_MS = 120_000;

let guardedNativeFetch: typeof globalThis.fetch | null = null;
let rendererGuardInstalled = false;

export class ApiRequestTimeoutError extends Error {
    readonly code = 'ALMA_API_TIMEOUT';
    readonly timeoutMs: number;

    constructor(timeoutMs: number) {
        super(`Alma API request timed out after ${Math.round(timeoutMs / 1000)}s`);
        this.name = 'ApiRequestTimeoutError';
        this.timeoutMs = timeoutMs;
    }
}

/**
 * Bound the wait for response headers from Alma's local API server. A shared
 * main-process stall used to leave every page-level loading flag pending
 * forever. Streaming responses are unaffected once their headers arrive.
 */
export async function fetchWithTimeout(input: RequestInfo | URL, init: RequestInit = {}, timeoutMs = DEFAULT_API_REQUEST_TIMEOUT_MS): Promise<Response> {
    const performFetch = guardedNativeFetch ?? globalThis.fetch;
    if (!Number.isFinite(timeoutMs) || timeoutMs <= 0) return performFetch(input, init);

    const controller = new AbortController();
    const upstream = init.signal;
    let timedOut = false;
    const forwardAbort = () => controller.abort(upstream?.reason);

    if (upstream?.aborted) {
        forwardAbort();
    } else {
        upstream?.addEventListener('abort', forwardAbort, { once: true });
    }

    const timer = setTimeout(() => {
        timedOut = true;
        controller.abort(new ApiRequestTimeoutError(timeoutMs));
    }, timeoutMs);

    try {
        return await performFetch(input, { ...init, signal: controller.signal });
    } catch (error) {
        if (timedOut) throw new ApiRequestTimeoutError(timeoutMs);
        throw error;
    } finally {
        clearTimeout(timer);
        upstream?.removeEventListener('abort', forwardAbort);
    }
}

/**
 * Catch local API calls made outside the service layer as well. This keeps a
 * missed page/component fetch from pinning a loading state forever. Service
 * clients can still use shorter operation-specific deadlines, and streams are
 * only timed until response headers arrive.
 */
export function installRendererFetchTimeoutGuard(timeoutMs = DEFAULT_RENDERER_FETCH_TIMEOUT_MS): void {
    if (rendererGuardInstalled || typeof globalThis.fetch !== 'function') return;
    guardedNativeFetch = globalThis.fetch.bind(globalThis);
    rendererGuardInstalled = true;
    globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) => fetchWithTimeout(input, init, timeoutMs)) as typeof globalThis.fetch;
}
