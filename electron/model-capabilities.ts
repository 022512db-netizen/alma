/**
 * Model Capabilities System
 *
 * This module provides a system for tracking and determining model capabilities
 * across different providers. Since not all provider APIs return complete capability
 * information, we maintain a known capabilities map for popular models.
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
 * Known model capabilities map
 * This provides capability information for popular models where the API
 * doesn't return complete capability data.
 *
 * Key format: provider-type:model-id or just model-id for universal patterns
 */
const KNOWN_MODEL_CAPABILITIES: Record<string, ModelCapabilities> = {
    // ============ OpenAI Models ============
    // GPT-4o series - multimodal with image input
    'gpt-4o': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 128000 },
    'gpt-4o-2024-11-20': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 128000 },
    'gpt-4o-2024-08-06': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 128000 },
    'gpt-4o-2024-05-13': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 128000 },
    'gpt-4o-mini': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 128000 },
    'gpt-4o-mini-2024-07-18': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 128000 },

    // GPT-4 Turbo series
    'gpt-4-turbo': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 128000 },
    'gpt-4-turbo-2024-04-09': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 128000 },
    'gpt-4-turbo-preview': { vision: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 128000 },

    // GPT-4 Vision
    'gpt-4-vision-preview': { vision: true, functionCalling: false, jsonMode: false, streaming: true, contextWindow: 128000 },

    // GPT-4 base series
    'gpt-4': { vision: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 8192 },
    'gpt-4-0613': { vision: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 8192 },
    'gpt-4-32k': { vision: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 32768 },

    // GPT-3.5 series
    'gpt-3.5-turbo': { vision: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 16385 },
    'gpt-3.5-turbo-0125': { vision: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 16385 },
    'gpt-3.5-turbo-1106': { vision: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 16385 },

    // OpenAI o-series reasoning models
    o1: { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },
    'o1-preview': { vision: true, functionCalling: false, jsonMode: false, streaming: false, reasoning: true, contextWindow: 128000 },
    'o1-mini': { vision: false, functionCalling: false, jsonMode: false, streaming: false, reasoning: true, contextWindow: 128000 },
    'o3-mini': { vision: false, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },

    // ============ Anthropic Models ============
    // Claude 4 series (latest)
    'claude-opus-4-5-20251101': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },
    'claude-opus-4-1-20250805': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },
    'claude-opus-4-20250514': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },
    'claude-sonnet-4-20250514': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },

    // Claude 3.7 series
    'claude-3-7-sonnet-20250219': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },
    'claude-3-7-sonnet-latest': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },

    // Claude 3.5 series
    'claude-3-5-sonnet-20241022': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 200000 },
    'claude-3-5-sonnet-20240620': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 200000 },
    'claude-3-5-haiku-20241022': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 200000 },
    'claude-3-5-haiku-latest': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 200000 },

    // Claude 3 series
    'claude-3-opus-20240229': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 200000 },
    'claude-3-sonnet-20240229': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 200000 },
    'claude-3-haiku-20240307': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 200000 },

    // Anthropic model aliases
    'claude-opus-4-5': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },
    'claude-opus-4-1': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },
    'claude-opus-4-0': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },
    'claude-sonnet-4-0': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 200000 },

    // ============ Google Gemini Models ============
    // Gemini 2.5 series - native image generation support
    'gemini-2.5-pro': { vision: true, imageOutput: false, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 1000000 },
    'gemini-2.5-pro-preview': {
        vision: true,
        imageOutput: false,
        functionCalling: true,
        jsonMode: true,
        streaming: true,
        reasoning: true,
        contextWindow: 1000000,
    },
    'gemini-2.5-flash': { vision: true, imageOutput: false, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 1000000 },
    'gemini-2.5-flash-preview': {
        vision: true,
        imageOutput: false,
        functionCalling: true,
        jsonMode: true,
        streaming: true,
        reasoning: true,
        contextWindow: 1000000,
    },
    'gemini-2.5-flash-preview-05-20': {
        vision: true,
        imageOutput: false,
        functionCalling: true,
        jsonMode: true,
        streaming: true,
        reasoning: true,
        contextWindow: 1000000,
    },

    // Gemini 2.0 series
    'gemini-2.0-flash': { vision: true, imageOutput: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 1000000 },
    'gemini-2.0-flash-exp': { vision: true, imageOutput: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 1000000 },
    'gemini-2.0-flash-thinking-exp': { vision: true, functionCalling: true, jsonMode: true, streaming: true, reasoning: true, contextWindow: 1000000 },

    // Gemini 1.5 series
    'gemini-1.5-pro': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 2000000 },
    'gemini-1.5-pro-latest': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 2000000 },
    'gemini-1.5-flash': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 1000000 },
    'gemini-1.5-flash-latest': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 1000000 },
    'gemini-1.5-flash-8b': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 1000000 },

    // Gemini 1.0 series
    'gemini-1.0-pro': { vision: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 32000 },
    'gemini-pro': { vision: false, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 32000 },
    'gemini-pro-vision': { vision: true, functionCalling: false, jsonMode: false, streaming: true, contextWindow: 16000 },

    // Gemini experimental/preview models with image output
    'gemini-2.5-flash-preview-image-generation': {
        vision: true,
        imageOutput: true,
        functionCalling: true,
        jsonMode: true,
        streaming: true,
        contextWindow: 1000000,
    },

    // ============ DeepSeek Models ============
    'deepseek-chat': { vision: true, functionCalling: true, jsonMode: true, streaming: true, contextWindow: 64000 },
    'deepseek-reasoner': { vision: false, functionCalling: false, jsonMode: false, streaming: true, reasoning: true, contextWindow: 64000 },
};

/**
 * Pattern-based capability detection for model IDs that match certain patterns
 */
const MODEL_CAPABILITY_PATTERNS: Array<{ pattern: RegExp; capabilities: ModelCapabilities }> = [
    // Gemini 2.x models generally support image output
    { pattern: /^gemini-.*image/, capabilities: { imageOutput: true, vision: true } },
    { pattern: /.*nano.*banana.*/, capabilities: { imageOutput: true, vision: true, reasoning: true } },
    // Claude models generally support vision
    { pattern: /^claude-/, capabilities: { vision: true, functionCalling: true, streaming: true } },
    // GPT-4o models support vision
    { pattern: /^gpt-4o/, capabilities: { vision: true, functionCalling: true, streaming: true } },
    // GPT-4 turbo models may support vision
    { pattern: /^gpt-4-turbo/, capabilities: { vision: true, functionCalling: true, streaming: true } },
];

/**
 * Get capabilities for a model, combining known capabilities with pattern matching
 */
export function getModelCapabilities(modelId: string, providerType?: string): ModelCapabilities {
    // First check exact match in known capabilities
    const exactMatch = KNOWN_MODEL_CAPABILITIES[modelId];
    if (exactMatch) {
        return exactMatch;
    }

    // Check with provider prefix
    if (providerType) {
        const withProviderPrefix = KNOWN_MODEL_CAPABILITIES[`${providerType}:${modelId}`];
        if (withProviderPrefix) {
            return withProviderPrefix;
        }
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
