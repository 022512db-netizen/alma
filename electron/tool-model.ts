import { databaseService, type Provider } from './database-sqlite';
import { providerRegistry } from './plugins/providerRegistry';

// Preferred tool models for each provider type (fast models that maintain quality)
// These are exact model IDs or patterns - ordered by preference (cost-effective + fast first)
const PREFERRED_TOOL_MODELS: Record<string, string[]> = {
    openai: ['gpt-4o-mini', 'gpt-4o-mini-2024-07-18', 'gpt-4o', 'gpt-4o-2024-11-20'],
    anthropic: ['claude-haiku-4-5-20251001', 'claude-3-5-haiku-20241022', 'claude-3-haiku-20240307'],
    google: ['gemini-2.5-flash', 'gemini-2.0-flash', 'gemini-2.0-flash-exp', 'gemini-1.5-flash'],
};

// Provider type priority order for auto-detection (plugin providers are included via their SDK type)
const PROVIDER_PRIORITY: Array<Provider['type'] | 'plugin'> = ['openai', 'anthropic', 'google', 'openrouter', 'custom', 'plugin'];

export interface ToolModelResult {
    model: string | null; // format: providerId:modelId
    isAutoDetected: boolean;
}

/**
 * Get the effective tool model - either user-configured or auto-detected
 */
export async function getEffectiveToolModel(): Promise<ToolModelResult> {
    // First check if user has manually configured a tool model
    const settings = databaseService.getSettings();
    if (settings) {
        try {
            const parsed = JSON.parse(settings.settingsData);
            if (parsed.toolModel?.model) {
                return {
                    model: parsed.toolModel.model,
                    isAutoDetected: false,
                };
            }
        } catch {
            // Ignore parse errors
        }
    }

    // Auto-detect based on enabled providers
    const autoDetected = await getAutoDetectedToolModel();
    return {
        model: autoDetected,
        isAutoDetected: true,
    };
}

// Extended provider info for unified handling of database and plugin providers
interface ExtendedProviderInfo {
    id: string;
    type: Provider['type'] | 'plugin';
    enabled: boolean;
    hasCredentials: boolean; // apiKey for DB providers, isAuthenticated for plugin providers
    sdkType?: 'openai' | 'openai-compatible' | 'google' | 'anthropic'; // SDK type for plugin providers
}

/**
 * Auto-detect the best tool model based on enabled providers
 */
export async function getAutoDetectedToolModel(): Promise<string | null> {
    const dbProviders = databaseService.getAllProviders();

    // Convert database providers to extended format
    const extendedDbProviders: ExtendedProviderInfo[] = dbProviders.map((p: Provider) => ({
        id: p.id,
        type: p.type,
        enabled: p.enabled,
        hasCredentials: !!p.apiKey,
    }));

    // Get plugin providers
    const pluginProvidersList = providerRegistry.list();
    const extendedPluginProviders: ExtendedProviderInfo[] = await Promise.all(
        pluginProvidersList.map(async registered => {
            const isAuth = await registered.definition.isAuthenticated();
            return {
                id: `plugin:${registered.pluginId}:${registered.definition.id}`,
                type: 'plugin' as const,
                enabled: true, // Plugin providers are always enabled when registered
                hasCredentials: isAuth,
                sdkType: registered.definition.sdkType ?? 'openai',
            };
        })
    );

    // Combine all providers
    const allProviders = [...extendedDbProviders, ...extendedPluginProviders];

    // Get enabled providers sorted by priority
    // Filter out ACP providers as they manage their own tools and are not suitable as tool models
    const enabledProviders = allProviders
        .filter(p => p.enabled && p.hasCredentials && p.type !== 'acp')
        .sort((a, b) => {
            const aIndex = PROVIDER_PRIORITY.indexOf(a.type);
            const bIndex = PROVIDER_PRIORITY.indexOf(b.type);
            return aIndex - bIndex;
        });

    for (const provider of enabledProviders) {
        // For plugin providers, use their SDK type to find preferred models
        const providerTypeForModels = provider.type === 'plugin' ? provider.sdkType : provider.type;
        const preferredModels = providerTypeForModels ? PREFERRED_TOOL_MODELS[providerTypeForModels] : undefined;
        if (!preferredModels || preferredModels.length === 0) continue;

        // Use the first (most preferred) model for this provider type
        // These are well-known model IDs that should always work with the provider
        const toolModel = preferredModels[0];
        return `${provider.id}:${toolModel}`;
    }

    return null;
}

/**
 * Get memory-specific tool model (falls back to general tool model)
 */
export async function getMemoryToolModel(): Promise<ToolModelResult> {
    // First check if user has configured a memory-specific tool model
    const settings = databaseService.getSettings();
    if (settings) {
        try {
            const parsed = JSON.parse(settings.settingsData);
            if (parsed.memory?.toolModel) {
                return {
                    model: parsed.memory.toolModel,
                    isAutoDetected: false,
                };
            }
        } catch {
            // Ignore parse errors
        }
    }

    // Fall back to general tool model
    return getEffectiveToolModel();
}
