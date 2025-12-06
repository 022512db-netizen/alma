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
 * Fetch capabilities from models.dev API and update cache
 */
async function fetchCapabilitiesFromApi(): Promise<void> {
    try {
        const response = await fetch(MODELS_DEV_API_URL);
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
 * Get capabilities from cache (synchronous, returns undefined if not cached)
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

/**
 * Pattern-based capability detection for model IDs that match certain patterns
 * Used as fallback when API data is not available
 */
const MODEL_CAPABILITY_PATTERNS: Array<{ pattern: RegExp; capabilities: ModelCapabilities }> = [
    // Gemini models with image output
    { pattern: /^gemini-.*image/, capabilities: { imageOutput: true, vision: true, streaming: true } },
    // Claude models generally support vision
    { pattern: /^claude-/, capabilities: { vision: true, functionCalling: true, jsonMode: true, streaming: true } },
    // GPT-4o models support vision
    { pattern: /^gpt-4o/, capabilities: { vision: true, functionCalling: true, jsonMode: true, streaming: true } },
    // GPT-4 turbo models may support vision
    { pattern: /^gpt-4-turbo/, capabilities: { vision: true, functionCalling: true, jsonMode: true, streaming: true } },
    // DeepSeek models
    { pattern: /^deepseek-/, capabilities: { functionCalling: true, streaming: true } },
    // Gemini models
    { pattern: /^gemini-/, capabilities: { vision: true, functionCalling: true, jsonMode: true, streaming: true } },
];

/**
 * Get capabilities for a model
 * Priority: 1. Cached API data, 2. Pattern matching, 3. Default
 */
export function getModelCapabilities(modelId: string, providerType?: string): ModelCapabilities {
    // First check cached API data
    const cachedCaps = getCachedCapabilities(modelId, providerType);
    if (cachedCaps) {
        return cachedCaps;
    }

    // Fall back to pattern matching
    for (const { pattern, capabilities } of MODEL_CAPABILITY_PATTERNS) {
        if (pattern.test(modelId)) {
            return capabilities;
        }
    }

    // Default capabilities for unknown models
    return {
        streaming: true,
    };
}

/**
 * Get capabilities for a model asynchronously (ensures cache is loaded first)
 */
export async function getModelCapabilitiesAsync(modelId: string, providerType?: string): Promise<ModelCapabilities> {
    await ensureCacheLoaded();
    return getModelCapabilities(modelId, providerType);
}

/**
 * Trigger a background refresh of the capabilities cache
 * (non-blocking, useful for keeping cache warm)
 */
export function refreshCapabilitiesCacheInBackground(): void {
    const now = Date.now();

    // Only refresh if cache is stale
    if (!capabilitiesCache || now - capabilitiesCache.fetchedAt >= CACHE_TTL_MS) {
        if (!fetchPromise) {
            fetchPromise = fetchCapabilitiesFromApi().finally(() => {
                fetchPromise = null;
            });
        }
    }
}

/**
 * Check if a model supports image output generation
 */
export function supportsImageOutput(modelId: string, providerType?: string): boolean {
    const capabilities = getModelCapabilities(modelId, providerType);
    return capabilities.imageOutput === true;
}

/**
 * Check if a model supports vision/image input
 */
export function supportsVision(modelId: string, providerType?: string): boolean {
    const capabilities = getModelCapabilities(modelId, providerType);
    return capabilities.vision === true;
}

/**
 * Check if a model supports function calling
 */
export function supportsFunctionCalling(modelId: string, providerType?: string): boolean {
    const capabilities = getModelCapabilities(modelId, providerType);
    return capabilities.functionCalling === true;
}

/**
 * Check if a model supports reasoning/extended thinking
 */
export function supportsReasoning(modelId: string, providerType?: string): boolean {
    const capabilities = getModelCapabilities(modelId, providerType);
    return capabilities.reasoning === true;
}

/**
 * Get a list of capability badges for display in UI
 */
export function getCapabilityBadges(modelId: string, providerType?: string): string[] {
    const capabilities = getModelCapabilities(modelId, providerType);
    const badges: string[] = [];

    if (capabilities.vision) badges.push('vision');
    if (capabilities.imageOutput) badges.push('image-gen');
    if (capabilities.functionCalling) badges.push('tools');
    if (capabilities.jsonMode) badges.push('json');
    if (capabilities.reasoning) badges.push('reasoning');
    if (capabilities.contextWindow) {
        if (capabilities.contextWindow >= 1000000) {
            badges.push(`${Math.round(capabilities.contextWindow / 1000000)}M ctx`);
        } else if (capabilities.contextWindow >= 1000) {
            badges.push(`${Math.round(capabilities.contextWindow / 1000)}K ctx`);
        }
    }

    return badges;
}

/**
 * Merge capabilities from API response with known capabilities
 * API capabilities take precedence where they exist
 */
export function mergeCapabilities(modelId: string, apiCapabilities: Partial<ModelCapabilities>, providerType?: string): ModelCapabilities {
    const knownCapabilities = getModelCapabilities(modelId, providerType);
    return {
        ...knownCapabilities,
        ...apiCapabilities,
    };
}
