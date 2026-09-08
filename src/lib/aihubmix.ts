export const AIHUBMIX_REQUEST_ROOT_URL = 'https://api.inferera.com';
export const AIHUBMIX_OPENAI_BASE_URL = `${AIHUBMIX_REQUEST_ROOT_URL}/v1`;

const LEGACY_AI_HUB_MIX_URLS = new Set(['https://aihubmix.com', 'https://aihubmix.com/v1']);

function normalizeConfiguredUrl(baseURL?: string | null): string {
    return (baseURL ?? '').trim().replace(/\/+$/, '');
}

export function isLegacyAihubmixBaseURL(baseURL?: string | null): boolean {
    const normalized = normalizeConfiguredUrl(baseURL);
    return normalized === '' || LEGACY_AI_HUB_MIX_URLS.has(normalized);
}

/** Resolve the OpenAI-compatible base URL used by direct HTTP/proxy paths. */
export function resolveAihubmixOpenAIBaseURL(baseURL?: string | null): string {
    const normalized = normalizeConfiguredUrl(baseURL);
    return normalized === '' || LEGACY_AI_HUB_MIX_URLS.has(normalized) ? AIHUBMIX_OPENAI_BASE_URL : normalized;
}

/**
 * Resolve the root expected by @aihubmix/ai-sdk-provider.
 *
 * The provider appends `/v1` (or `/gemini/v1beta`) itself, while Alma stores
 * OpenAI-compatible endpoints with `/v1` in the Request URL field.
 */
export function resolveAihubmixSdkRootURL(baseURL?: string | null): string {
    const openAIBaseURL = resolveAihubmixOpenAIBaseURL(baseURL);
    return openAIBaseURL.endsWith('/v1') ? openAIBaseURL.slice(0, -3) : openAIBaseURL;
}
