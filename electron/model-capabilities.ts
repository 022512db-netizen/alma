/**
 * Model Capabilities System
 *
 * This module provides a system for tracking and determining model capabilities
 * across different providers. Capabilities are fetched from models.dev API
 * and cached for 10 minutes.
 */

export interface ModelCapabilities {
    /** Model supports vision/image input */
    vision?: boolean;
    /** Model can generate images as output */
    imageOutput?: boolean;
    /** Model supports function/tool calling */
    functionCalling?: boolean;
    /** Model supports JSON mode / structured output */
    jsonMode?: boolean;
    /** Model supports streaming responses */
    streaming?: boolean;
    /** Model supports extended thinking / reasoning */
    reasoning?: boolean;
    /** Context window size in tokens */
    contextWindow?: number;
    /** Maximum output tokens */
    maxOutputTokens?: number;
}

export interface ModelInfo {
    id: string;
    name: string;
    capabilities: ModelCapabilities;
}

/**
 * API response types from models.dev
 */
interface ModelsDevApiModel {
    id: string;
    name: string;
    attachment?: boolean;
    reasoning?: boolean;
    tool_call?: boolean;
    structured_output?: boolean;
    temperature?: boolean;
    modalities?: {
        input?: string[];
        output?: string[];
    };
    limit?: {
        context?: number;
        output?: number;
    };
}

interface ModelsDevApiProvider {
    id: string;
    name: string;
    models: Record<string, ModelsDevApiModel>;
}

type ModelsDevApiResponse = Record<string, ModelsDevApiProvider>;

/**
 * Cache for model capabilities from API
 */
interface CapabilitiesCache {
    data: Record<string, ModelCapabilities>;
    fetchedAt: number;
}

const CACHE_TTL_MS = 10 * 60 * 1000; // 10 minutes
const MODELS_DEV_API_URL = 'https://models.dev/api.json';
const FETCH_TIMEOUT_MS = 10_000; // 10 seconds timeout for API fetch

let capabilitiesCache: CapabilitiesCache | null = null;
let fetchPromise: Promise<void> | null = null;

/**
 * Transform API model data to our ModelCapabilities format
 */
function transformApiModelToCapabilities(apiModel: ModelsDevApiModel): ModelCapabilities {
    const inputModalities = apiModel.modalities?.input ?? [];
    const outputModalities = apiModel.modalities?.output ?? [];

    return {
        vision: inputModalities.includes('image') || inputModalities.includes('video') || apiModel.attachment === true,
        imageOutput: outputModalities.includes('image'),
        functionCalling: apiModel.tool_call === true,
        jsonMode: apiModel.structured_output === true,
        streaming: true, // Most modern models support streaming
        reasoning: apiModel.reasoning === true,
        contextWindow: apiModel.limit?.context,
        maxOutputTokens: apiModel.limit?.output,
    };
}

/**
 * Fetch with timeout helper
 */
async function fetchWithTimeout(url: string, timeoutMs: number): Promise<Response> {
    const controller = new AbortController();
    const timeoutId = setTimeout(() => controller.abort(), timeoutMs);

    try {
        const response = await fetch(url, { signal: controller.signal });
        return response;
    } finally {
        clearTimeout(timeoutId);
    }
}

/**
 * Fetch capabilities from models.dev API and update cache
 */
async function fetchCapabilitiesFromApi(): Promise<void> {
    try {
        const response = await fetchWithTimeout(MODELS_DEV_API_URL, FETCH_TIMEOUT_MS);
        if (!response.ok) {
            throw new Error(`Failed to fetch models.dev API: ${response.status}`);
        }

        const apiData: ModelsDevApiResponse = await response.json();
        const capabilities: Record<string, ModelCapabilities> = {};

        // Process each provider and its models
        for (const provider of Object.values(apiData)) {
            if (!provider.models) continue;

            for (const model of Object.values(provider.models)) {
                // Store by model ID
                capabilities[model.id] = transformApiModelToCapabilities(model);

                // Also store with provider prefix for disambiguation
                capabilities[`${provider.id}:${model.id}`] = capabilities[model.id];
            }
        }

        capabilitiesCache = {
            data: capabilities,
            fetchedAt: Date.now(),
        };

        console.log(`[ModelCapabilities] Cached ${Object.keys(capabilities).length} model capabilities from API`);
    } catch (error) {
        console.error('[ModelCapabilities] Failed to fetch capabilities from API:', error);
        // Keep existing cache if fetch fails
    }
}

/**
 * Ensure capabilities cache is loaded and fresh
 */
async function ensureCacheLoaded(): Promise<void> {
    const now = Date.now();

    // Check if cache is fresh
    if (capabilitiesCache && now - capabilitiesCache.fetchedAt < CACHE_TTL_MS) {
        return;
    }

    // If already fetching, wait for that request
    if (fetchPromise) {
        await fetchPromise;
        return;
    }

    // Start new fetch
    fetchPromise = fetchCapabilitiesFromApi();
    await fetchPromise;
    fetchPromise = null;
}

/**
 * Initialize capabilities cache (call this at app startup)
 */
export async function initializeCapabilitiesCache(): Promise<void> {
    await ensureCacheLoaded();
}

/**
 * Get capabilities from cache
 */
function getCachedCapabilities(modelId: string, providerType?: string): ModelCapabilities | undefined {
    if (!capabilitiesCache) return undefined;

    // Try exact match first
    if (capabilitiesCache.data[modelId]) {
        return capabilitiesCache.data[modelId];
    }

    // Try with provider prefix
    if (providerType && capabilitiesCache.data[`${providerType}:${modelId}`]) {
        return capabilitiesCache.data[`${providerType}:${modelId}`];
    }

    return undefined;
}

/** Default capabilities for unknown models */
const DEFAULT_CAPABILITIES: ModelCapabilities = {
    streaming: true,
};

/**
 * Get capabilities for a model (async)
 * Ensures cache is loaded, then looks up capabilities
 */
export async function getModelCapabilities(modelId: string, providerType?: string): Promise<ModelCapabilities> {
    // Ensure cache is loaded
    await ensureCacheLoaded();

    // Look up from cache
    const cachedCaps = getCachedCapabilities(modelId, providerType);
    if (cachedCaps) {
        return cachedCaps;
    }

    // Return default for unknown models
    return DEFAULT_CAPABILITIES;
}

/**
 * Check if a model supports image output generation
 */
export async function supportsImageOutput(modelId: string, providerType?: string): Promise<boolean> {
    const capabilities = await getModelCapabilities(modelId, providerType);
    return capabilities.imageOutput === true;
}

/**
 * Check if a model supports vision/image input
 */
export async function supportsVision(modelId: string, providerType?: string): Promise<boolean> {
    const capabilities = await getModelCapabilities(modelId, providerType);
    return capabilities.vision === true;
}

/**
 * Check if a model supports function calling
 */
export async function supportsFunctionCalling(modelId: string, providerType?: string): Promise<boolean> {
    const capabilities = await getModelCapabilities(modelId, providerType);
    return capabilities.functionCalling === true;
}

/**
 * Check if a model supports reasoning/extended thinking
 */
export async function supportsReasoning(modelId: string, providerType?: string): Promise<boolean> {
    const capabilities = await getModelCapabilities(modelId, providerType);
    return capabilities.reasoning === true;
}
