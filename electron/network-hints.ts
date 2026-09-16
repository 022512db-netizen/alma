/**
 * Per-request timeout/retry hints for `networkFetch` that AI SDK callers can pass
 * through the `headers` option (the SDK exposes no other per-call channel to the
 * provider's fetch). `networkFetch` / `wrapFetchWithProxy` consume and STRIP them;
 * they are never sent upstream. Kept in a dependency-free module so callers such
 * as the context compactor don't have to import the network stack.
 */
export const ALMA_TIMEOUT_HEADER = 'x-alma-timeout-ms';
export const ALMA_RETRY_ATTEMPTS_HEADER = 'x-alma-retry-attempts';
