/**
 * Per-request timeout/retry hints for `networkFetch` that AI SDK callers can pass
 * through the `headers` option (the SDK exposes no other per-call channel to the
 * provider's fetch). `networkFetch` / `wrapFetchWithProxy` consume and STRIP them;
 * they are never sent upstream. Kept in a dependency-free module so callers such
 * as the context compactor don't have to import the network stack.
 */
export const ALMA_TIMEOUT_HEADER = 'x-alma-timeout-ms';
export const ALMA_RETRY_ATTEMPTS_HEADER = 'x-alma-retry-attempts';
/**
 * Which generation an LLM request belongs to. The SSE bytes of that request
 * keep only that generation's inactivity watchdog alive (see
 * `addSSEActivityListener`); bytes from any other request (title generation,
 * memory, another thread) no longer count as proof that this turn is alive.
 */
export const ALMA_ACTIVITY_KEY_HEADER = 'x-alma-activity-key';

/**
 * The chat's Fast-mode choice for a plugin provider whose model offers the
 * priority service tier. Unlike the hints above this one is NOT consumed by
 * the network layer: it is addressed to the provider plugin's own fetch
 * (e.g. OpenAI Codex Auth), which sets `service_tier` on the body and removes
 * the header. It is sent only for models that list 'priority', so providers
 * that never read it never see it. The AI SDK's own `serviceTier` option is no
 * use here: it drops the field for model ids it does not recognize (gpt-6-*).
 */
export const ALMA_SERVICE_TIER_HEADER = 'x-alma-service-tier';

export function serviceTierHeader(serviceTiers: readonly string[] | undefined, fastMode: boolean | null | undefined): Record<string, string> {
    // No choice on the chat: send nothing, and the plugin's own default applies.
    if (!serviceTiers?.includes('priority') || fastMode == null) return {};
    return { [ALMA_SERVICE_TIER_HEADER]: fastMode ? 'priority' : 'default' };
}
