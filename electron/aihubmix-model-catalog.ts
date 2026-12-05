import { fetchJsonWithDeadline } from './fetch-json-deadline';
import { networkFetch } from './network';
import type { StoredModelCapabilities } from './database-schema';
import { AIHUBMIX_REQUEST_ROOT_URL } from '../shared/lib/aihubmix';
import { authEndpoint } from './auth-endpoint';

export const AIHUBMIX_MODEL_CATALOG_URL = `${AIHUBMIX_REQUEST_ROOT_URL}/api/v1/models`;

const CACHE_TTL_MS = 10 * 60 * 1000;
const FETCH_FAILURE_BACKOFF_MS = 5 * 60 * 1000;
const FETCH_TIMEOUT_MS = 3_000;

export interface AihubmixModelMetadata {
    id: string;
    name: string;
    description?: string;
    endpoints: string[];
    inputModalities: string[];
    outputModalities: string[];
    capabilities: StoredModelCapabilities;
}

interface CatalogCache {
    models: Map<string, AihubmixModelMetadata>;
    fetchedAt: number;
}

let cache: CatalogCache | null = null;
let fetchPromise: Promise<CatalogCache | null> | null = null;
let lastFailureAt = 0;

function stringList(value: unknown): string[] {
    if (Array.isArray(value)) return value.filter((item): item is string => typeof item === 'string').map(item => item.trim().toLowerCase());
    if (typeof value !== 'string') return [];
    return value
        .split(',')
        .map(item => item.trim().toLowerCase())
        .filter(Boolean);
}

function finitePositiveNumber(value: unknown): number | undefined {
    const parsed = typeof value === 'number' ? value : typeof value === 'string' ? Number(value) : NaN;
    return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
}

function optionalNumber(value: unknown): number | undefined {
    const parsed = typeof value === 'number' ? value : typeof value === 'string' ? Number(value) : NaN;
    return Number.isFinite(parsed) ? parsed : undefined;
}

function readRecord(value: unknown): Record<string, unknown> | undefined {
    return value && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>) : undefined;
}

export function parseAihubmixModelCatalog(payload: unknown): Map<string, AihubmixModelMetadata> {
    const root = readRecord(payload);
    const rows = Array.isArray(root?.data) ? root.data : [];
    const models = new Map<string, AihubmixModelMetadata>();

    for (const raw of rows) {
        const model = readRecord(raw);
        if (!model) continue;
        const id = typeof model.model_id === 'string' ? model.model_id.trim() : '';
        if (!id) continue;

        const features = stringList(model?.features);
        const endpoints = stringList(model?.endpoints);
        const inputModalities = stringList(model?.input_modalities);
        const outputModalities = stringList(model?.output_modalities);
        const types = stringList(model?.types);
        const pricing = readRecord(model?.pricing);
        const parsedPricing = pricing
            ? {
                  input: optionalNumber(pricing.input),
                  output: optionalNumber(pricing.output),
                  cacheRead: optionalNumber(pricing.cache_read),
                  cacheWrite: optionalNumber(pricing.cache_write),
              }
            : undefined;
        const hasPricing = parsedPricing && Object.values(parsedPricing).some(value => value !== undefined);
        const hasInputModalities = inputModalities.length > 0;
        const hasOutputModalities = outputModalities.length > 0;

        const capabilities: StoredModelCapabilities = {
            ...(hasInputModalities ? { vision: inputModalities.includes('image') } : {}),
            ...(hasOutputModalities || types.length > 0 ? { imageOutput: outputModalities.includes('image') || types.includes('image_generation') } : {}),
            functionCalling: model.tool_call === true || features.includes('tools') || features.includes('function_calling'),
            jsonMode: features.includes('structured_outputs'),
            reasoning: model.reasoning === true || features.includes('thinking'),
            streaming: endpoints.some(endpoint => ['chat_completions', 'responses', 'claude_api'].includes(endpoint)),
            contextWindow: finitePositiveNumber(model.context_length),
            maxOutputTokens: finitePositiveNumber(model.max_output),
            ...(hasPricing ? { pricing: parsedPricing } : {}),
        };

        models.set(id.toLowerCase(), {
            id,
            name: typeof model.model_name === 'string' && model.model_name.trim() ? model.model_name.trim() : id,
            ...(typeof model.desc === 'string' && model.desc.trim() ? { description: model.desc.trim() } : {}),
            endpoints,
            inputModalities,
            outputModalities,
            capabilities,
        });
    }

    return models;
}

async function refreshCatalog(fetchImpl: typeof fetch): Promise<CatalogCache | null> {
    try {
        // One deadline over headers + body + parse: a body that stalls after the
        // headers must not leave this refresh (and everyone awaiting it) pending.
        const json = await fetchJsonWithDeadline(
            fetchImpl,
            // The contract suite's mock serves it (ALMA_TEST_AUTH_BASE); never the real host in tests.
            authEndpoint(AIHUBMIX_MODEL_CATALOG_URL),
            { headers: { 'Content-Type': 'application/json', 'APP-Code': 'OJQA1051' } },
            FETCH_TIMEOUT_MS,
            'AIHubMix model catalog'
        );
        const models = parseAihubmixModelCatalog(json);
        const result = { models, fetchedAt: Date.now() };
        cache = result;
        lastFailureAt = 0;
        return result;
    } catch (error) {
        lastFailureAt = Date.now();
        console.warn('[AIHubMix] Detailed model catalog unavailable:', error instanceof Error ? error.message : error);
        return cache;
    }
}

export async function getAihubmixModelCatalog(fetchImpl: typeof fetch = networkFetch): Promise<Map<string, AihubmixModelMetadata>> {
    const now = Date.now();
    if (cache && now - cache.fetchedAt < CACHE_TTL_MS) return cache.models;
    if (!cache && lastFailureAt && now - lastFailureAt < FETCH_FAILURE_BACKOFF_MS) return new Map();

    if (!fetchPromise && !(cache && lastFailureAt && now - lastFailureAt < FETCH_FAILURE_BACKOFF_MS)) {
        const refresh = refreshCatalog(fetchImpl).finally(() => {
            if (fetchPromise === refresh) fetchPromise = null;
        });
        fetchPromise = refresh;
    }
    // A stale catalog is served as-is while the refresh runs in the background;
    // only a cold start waits (bounded by FETCH_TIMEOUT_MS).
    if (cache) return cache.models;
    return (await fetchPromise)?.models ?? new Map();
}

export async function getAihubmixModelMetadata(modelId: string, fetchImpl: typeof fetch = networkFetch): Promise<AihubmixModelMetadata | undefined> {
    if (!modelId) return undefined;
    return (await getAihubmixModelCatalog(fetchImpl)).get(modelId.trim().toLowerCase());
}

/**
 * Read already-fetched provider metadata without touching the network. This is
 * used by synchronous model-list endpoints after the startup prewarm finishes.
 */
export function getCachedAihubmixModelMetadata(modelId: string): AihubmixModelMetadata | undefined {
    if (!modelId) return undefined;
    return cache?.models.get(modelId.trim().toLowerCase());
}

export function resetAihubmixModelCatalogForTests(): void {
    cache = null;
    fetchPromise = null;
    lastFailureAt = 0;
}
