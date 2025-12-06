/**
 * Utility functions for parsing model strings in the format "providerId:modelId"
 *
 * Important: Model IDs themselves can contain colons (e.g., "openai:gpt-4:latest"),
 * so we only split on the FIRST colon to get the provider ID.
 */

export interface ParsedModel {
    providerId: string;
    modelId: string;
}

/**
 * Parse a model string in the format "providerId:modelId" into its components.
 * Only splits on the first colon, preserving any colons in the model ID.
 *
 * @example
 * parseModelString("openai:gpt-4") => { providerId: "openai", modelId: "gpt-4" }
 * parseModelString("custom:my-model:v2") => { providerId: "custom", modelId: "my-model:v2" }
 * parseModelString("invalid") => null
 *
 * @param modelString - The model string to parse
 * @returns ParsedModel object or null if invalid format
 */
export function parseModelString(modelString: string): ParsedModel | null {
    if (!modelString) {
        return null;
    }

    const colonIndex = modelString.indexOf(':');
    if (colonIndex === -1) {
        return null;
    }

    const providerId = modelString.substring(0, colonIndex);
    const modelId = modelString.substring(colonIndex + 1);

    if (!providerId || !modelId) {
        return null;
    }

    return { providerId, modelId };
}

/**
 * Extract just the model ID from a model string, handling colons in the model name.
 *
 * @example
 * extractModelId("openai:gpt-4") => "gpt-4"
 * extractModelId("custom:my-model:v2") => "my-model:v2"
 * extractModelId("invalid") => "invalid" (returns as-is if no colon)
 *
 * @param modelString - The model string to extract from
 * @returns The model ID portion, or the original string if no colon found
 */
export function extractModelId(modelString: string): string {
    if (!modelString) {
        return modelString;
    }

    const colonIndex = modelString.indexOf(':');
    if (colonIndex === -1) {
        return modelString;
    }

    return modelString.substring(colonIndex + 1) || modelString;
}

/**
 * Extract just the provider ID from a model string.
 *
 * @example
 * extractProviderId("openai:gpt-4") => "openai"
 * extractProviderId("custom:my-model:v2") => "custom"
 * extractProviderId("invalid") => null
 *
 * @param modelString - The model string to extract from
 * @returns The provider ID portion, or null if no colon found
 */
export function extractProviderId(modelString: string): string | null {
    if (!modelString) {
        return null;
    }

    const colonIndex = modelString.indexOf(':');
    if (colonIndex === -1) {
        return null;
    }

    const providerId = modelString.substring(0, colonIndex);
    return providerId || null;
}

/**
 * Create a model string from provider ID and model ID components.
 *
 * @param providerId - The provider ID
 * @param modelId - The model ID (can contain colons)
 * @returns Combined model string in "providerId:modelId" format
 */
export function createModelString(providerId: string, modelId: string): string {
    return `${providerId}:${modelId}`;
}
