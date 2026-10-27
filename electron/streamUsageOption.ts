/**
 * Ask custom OpenAI-compatible endpoints for usage on streamed responses.
 *
 * @ai-sdk/openai-compatible only sends `stream_options: { include_usage: true }`
 * when the provider is created with `includeUsage: true`. Custom "OpenAI Chat"
 * providers were created without it, so streams carried no token counts and the
 * context meter fell back to an estimate — 374K shown for requests the
 * provider's own dashboard billed at over 700K (Discord #bug-report: Margma).
 *
 * A few older proxies reject the unknown `stream_options` field with a 4xx, so
 * when a request that carried it fails and the error body names it, the same
 * request is sent once more without it. Those streams simply have no usage, as
 * before.
 */

export function wrapFetchWithStreamUsageFallback(baseFetch: typeof fetch): typeof fetch {
    return async (input, init) => {
        const res = await baseFetch(input, init);
        if (res.ok || res.status < 400 || res.status >= 500 || typeof init?.body !== 'string') return res;
        let bodyObj: Record<string, unknown>;
        try {
            bodyObj = JSON.parse(init.body);
        } catch {
            return res;
        }
        if (!bodyObj || typeof bodyObj !== 'object' || !('stream_options' in bodyObj)) return res;
        const errText = await res
            .clone()
            .text()
            .catch(() => '');
        if (!/stream_options|include_usage/i.test(errText)) return res;
        delete bodyObj.stream_options;
        return baseFetch(input, { ...init, body: JSON.stringify(bodyObj) });
    };
}
