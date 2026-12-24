/**
 * What a custom provider's model overrides on its own (Settings → Providers →
 * the model's options): extra headers, and fields merged into every request
 * body. Chat turns and utility calls both go through here, so the page's
 * "merged into every request body for this model" holds for both.
 */

/** The model's own headers spread over the provider's, key by key. */
export function withModelHeaders(
    modelHeaders: string | null | undefined,
    headers: Record<string, string> | undefined
): Record<string, string> | undefined {
    if (!modelHeaders) return headers;
    try {
        return { ...headers, ...JSON.parse(modelHeaders) };
    } catch (e) {
        console.error('Failed to parse per-model custom headers:', e);
        return headers;
    }
}

/**
 * Merges a model's Extra Body (e.g. {"chat_template_kwargs":
 * {"enable_thinking": false}}) into every JSON request body; its value wins.
 */
export function withModelExtraBody(extraBody: string | null | undefined, next: typeof fetch): typeof fetch {
    if (!extraBody) return next;
    let extra: Record<string, unknown> | undefined;
    try {
        extra = JSON.parse(extraBody);
    } catch (e) {
        console.error('Failed to parse per-model extra body:', e);
    }
    if (!extra) return next;
    return async (input, init) => {
        if (init?.body && typeof init.body === 'string') {
            try {
                return next(input, { ...init, body: JSON.stringify({ ...JSON.parse(init.body), ...extra }) });
            } catch {
                /* non-JSON body — send as-is */
            }
        }
        return next(input, init);
    };
}
