/**
 * WebSearch and WebFetch through DeepSeek's Search and Fetch APIs
 * (Discord: me9rez), for Settings → Web Search → DeepSeek. The key and the
 * address are the DeepSeek provider's, so nothing is entered twice.
 *
 *   POST {base}/v1/tools/search  {query, count 1–50, need_content}
 *        → {results: [{title, url, snippet, summary, content, date, …}]}
 *   POST {base}/v1/tools/fetch   {url} → {title, content (Markdown)}
 *
 * Errors are OpenAI-shaped ({error: {message}}); each status gets a message
 * that says what to do (api-docs.deepseek.com/api/search, /api/fetch).
 */
import { databaseService } from '../database-sqlite';
import { primaryApiKey } from '../multi-key-fetch';
import { networkFetch } from '../network';

export interface DeepSeekWebConfig {
    apiKey: string;
    /** The provider's address without /v1 or /anthropic, e.g. https://api.deepseek.com. */
    base: string;
}

export interface DeepSeekSearchResult {
    title: string;
    url: string;
    snippet?: string;
    summary?: string;
    content?: string;
    date?: string;
}

type ProviderLike = { type: string; enabled?: boolean | null; apiKey?: string | null; baseURL?: string | null };

/** The provider's address with the API path the model clients add removed. */
export function deepSeekWebBase(baseURL: string | null | undefined): string {
    let base = (baseURL ?? '').trim().replace(/\/+$/, '');
    if (!base) return 'https://api.deepseek.com';
    base = base.replace(/\/(anthropic|v1)$/i, '').replace(/\/+$/, '');
    return base || 'https://api.deepseek.com';
}

/** The first enabled DeepSeek provider with a key, or null. */
export function deepSeekWebConfigFrom(providers: ProviderLike[]): DeepSeekWebConfig | null {
    for (const p of providers) {
        if (p.type !== 'deepseek' || p.enabled === false) continue;
        const apiKey = primaryApiKey(p.apiKey);
        if (apiKey) return { apiKey, base: deepSeekWebBase(p.baseURL) };
    }
    return null;
}

export function deepSeekWebConfig(): DeepSeekWebConfig | null {
    try {
        return deepSeekWebConfigFrom(databaseService.getAllProviders());
    } catch (error) {
        console.warn('[DeepSeekWeb] Could not read providers:', error);
        return null;
    }
}

export class DeepSeekWebError extends Error {
    constructor(
        message: string,
        readonly status?: number
    ) {
        super(message);
        this.name = 'DeepSeekWebError';
    }
}

/** A message for a failed call: what went wrong and what to do about it. */
export function deepSeekWebErrorMessage(api: 'Search' | 'Fetch', status: number, detail: string, base: string): string {
    const said = detail ? ` (${detail})` : '';
    switch (status) {
        case 401:
            return `DeepSeek ${api} API: the API key was rejected (401)${said}. Check the DeepSeek provider's key in Settings → Providers.`;
        case 402:
            return `DeepSeek ${api} API: insufficient balance (402). Top up the DeepSeek account, or switch Settings → Web Search back to Google.`;
        case 403:
            return `DeepSeek ${api} API: the request was refused by DeepSeek's security policy (403)${said}.`;
        case 404:
            return api === 'Fetch'
                ? `DeepSeek Fetch API: no usable content at this URL (404)${said}.`
                : `DeepSeek Search API: ${base} has no Search API (404). It needs DeepSeek's official address or a proxy that forwards /v1/tools/search.`;
        case 408:
        case 504:
            return `DeepSeek ${api} API timed out (${status}). Try again.`;
        case 429:
            return `DeepSeek ${api} API: too many requests (429). Wait a moment and try again.`;
        default:
            return `DeepSeek ${api} API failed (${status})${said}.`;
    }
}

const TIMEOUT_MS = { Search: 45_000, Fetch: 60_000 } as const;

async function call<T>(api: 'Search' | 'Fetch', cfg: DeepSeekWebConfig, body: object, abortSignal?: AbortSignal): Promise<T> {
    const url = `${cfg.base}/v1/tools/${api.toLowerCase()}`;
    const timeout = AbortSignal.timeout(TIMEOUT_MS[api]);
    const signal = abortSignal ? AbortSignal.any([abortSignal, timeout]) : timeout;
    let response: Response;
    try {
        response = await networkFetch(url, {
            method: 'POST',
            headers: { Authorization: `Bearer ${cfg.apiKey}`, 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
            signal,
        });
    } catch (error) {
        if (abortSignal?.aborted) throw error;
        if (timeout.aborted) throw new DeepSeekWebError(`DeepSeek ${api} API timed out after ${TIMEOUT_MS[api] / 1000}s. Try again.`);
        throw new DeepSeekWebError(`DeepSeek ${api} API could not be reached at ${cfg.base}: ${error instanceof Error ? error.message : String(error)}`);
    }
    const text = await response.text();
    if (!response.ok) {
        let detail = '';
        try {
            const parsed = JSON.parse(text) as { error?: { message?: unknown } };
            if (typeof parsed?.error?.message === 'string') detail = parsed.error.message;
        } catch {
            detail = text.slice(0, 200).trim();
        }
        throw new DeepSeekWebError(deepSeekWebErrorMessage(api, response.status, detail, cfg.base), response.status);
    }
    try {
        return JSON.parse(text) as T;
    } catch {
        throw new DeepSeekWebError(`DeepSeek ${api} API answered with something that is not JSON (is ${cfg.base} DeepSeek's address?).`);
    }
}

const str = (v: unknown): string | undefined => (typeof v === 'string' && v.trim() ? v : undefined);

export async function deepSeekSearch(
    cfg: DeepSeekWebConfig,
    query: string,
    count: number,
    needContent: boolean,
    abortSignal?: AbortSignal
): Promise<DeepSeekSearchResult[]> {
    // The API takes at most 128 characters.
    const q = Array.from(query).slice(0, 128).join('');
    const body = await call<{ results?: unknown }>(
        'Search',
        cfg,
        { query: q, count: Math.min(50, Math.max(1, Math.floor(count))), need_content: needContent },
        abortSignal
    );
    const raw = Array.isArray(body?.results) ? body.results : [];
    const out: DeepSeekSearchResult[] = [];
    for (const r of raw as Record<string, unknown>[]) {
        const url = str(r?.url);
        if (!url) continue;
        out.push({
            title: str(r.title) ?? url,
            url,
            snippet: str(r.snippet),
            summary: str(r.summary),
            content: str(r.content),
            date: str(r.date),
        });
    }
    return out;
}

export async function deepSeekFetch(cfg: DeepSeekWebConfig, url: string, abortSignal?: AbortSignal): Promise<{ title: string; content: string }> {
    const body = await call<{ title?: unknown; content?: unknown }>('Fetch', cfg, { url }, abortSignal);
    const content = typeof body?.content === 'string' ? body.content : '';
    if (!content.trim()) throw new DeepSeekWebError('DeepSeek Fetch API returned no content for this URL.', 404);
    return { title: typeof body.title === 'string' ? body.title : '', content };
}

/** Settings → Web Search's engine is DeepSeek. */
export function webEngineIsDeepSeek(): boolean {
    try {
        const raw = databaseService.getSettings()?.settingsData;
        return raw ? JSON.parse(raw)?.webSearch?.engine === 'deepseek' : false;
    } catch {
        return false;
    }
}
