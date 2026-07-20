/**
 * Provider type constants for the renderer process.
 * These mirror the constants in electron/database-schema.ts for use in frontend components.
 */

/**
 * Provider types stored in the database.
 */
export const DATABASE_PROVIDER_TYPES = [
    'openai',
    'anthropic',
    'google',
    'aihubmix',
    'openrouter',
    'deepseek',
    'copilot',
    'azure',
    'moonshot',
    'custom',
    'acp',
    'claude-subscription',
    'zai-coding-plan',
    'kimi-coding-plan',
    'opencode-go',
    'cloudflare-ai-gateway',
    'ollama',
    'volcengine',
] as const;

export type DatabaseProviderType = (typeof DATABASE_PROVIDER_TYPES)[number];

/**
 * All supported provider types including plugin providers.
 */
export const PROVIDER_TYPES = [...DATABASE_PROVIDER_TYPES, 'plugin'] as const;

export type ProviderType = (typeof PROVIDER_TYPES)[number];

/**
 * Provider types that support embedding models.
 */
export const EMBEDDING_CAPABLE_PROVIDER_TYPES = [
    'openai',
    'google',
    'aihubmix',
    'openrouter',
    'deepseek',
    'azure',
    'moonshot',
    'volcengine',
    'custom',
    'ollama',
] as const;

export type EmbeddingCapableProviderType = (typeof EMBEDDING_CAPABLE_PROVIDER_TYPES)[number];

/**
 * Check if a provider type supports embedding models.
 */
export function isEmbeddingCapableProvider(type: string): type is EmbeddingCapableProviderType {
    return (EMBEDDING_CAPABLE_PROVIDER_TYPES as readonly string[]).includes(type);
}

/**
 * Check if a plugin provider supports embeddings based on its SDK type.
 */
export function isPluginEmbeddingCapable(sdkType: string | null | undefined): boolean {
    if (!sdkType) return false;
    return sdkType === 'openai' || sdkType === 'google';
}

/**
 * Map a provider type to its embedding SDK type.
 */
export function getEmbeddingSdkType(type: string): 'openai' | 'google' | 'custom' {
    if (
        type === 'openai' ||
        type === 'aihubmix' ||
        type === 'openrouter' ||
        type === 'deepseek' ||
        type === 'azure' ||
        type === 'moonshot' ||
        type === 'volcengine' ||
        type === 'ollama'
    ) {
        return 'openai';
    }
    if (type === 'google') {
        return 'google';
    }
    return 'custom';
}
