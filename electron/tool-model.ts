import { databaseService, type Provider } from './database-sqlite';

// Preferred tool model patterns for each provider type (fast models that maintain quality)
// These are patterns to match against model IDs - ordered by preference
const PREFERRED_TOOL_MODEL_PATTERNS: Record<string, string[]> = {
    openai: ['gpt-4o-mini'],
    anthropic: ['claude-3-5-haiku', 'claude-3-haiku'],
    google: ['gemini-2.0-flash', 'gemini-1.5-flash', 'gemini-2.5-flash'],
};

// Provider type priority order for auto-detection
const PROVIDER_PRIORITY: Array<Provider['type']> = ['openai', 'anthropic', 'google', 'openrouter', 'custom'];

// Find the best matching model from provider's models list
function findMatchingModel(models: Provider['models'], patterns: string[]): string | undefined {
    for (const pattern of patterns) {
        // Find a model that contains the pattern (case-insensitive)
        const match = models.find(m => m.id.toLowerCase().includes(pattern.toLowerCase()));
        if (match) {
            return match.id;
        }
    }
    return undefined;
}

export interface ToolModelResult {
    model: string | null; // format: providerId:modelId
    isAutoDetected: boolean;
}

/**
 * Get the effective tool model - either user-configured or auto-detected
 */
export function getEffectiveToolModel(): ToolModelResult {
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
    const autoDetected = getAutoDetectedToolModel();
    return {
        model: autoDetected,
        isAutoDetected: true,
    };
}

/**
 * Auto-detect the best tool model based on enabled providers
 */
export function getAutoDetectedToolModel(): string | null {
    const providers = databaseService.getAllProviders();

    // Get enabled providers sorted by priority
    const enabledProviders = providers
        .filter((p: Provider) => p.enabled && p.apiKey)
        .sort((a: Provider, b: Provider) => {
            const aIndex = PROVIDER_PRIORITY.indexOf(a.type);
            const bIndex = PROVIDER_PRIORITY.indexOf(b.type);
            return aIndex - bIndex;
        });

    for (const provider of enabledProviders) {
        const patterns = PREFERRED_TOOL_MODEL_PATTERNS[provider.type];
        if (!patterns) continue;

        // Try to find a matching model from the provider's available models
        if (provider.models && provider.models.length > 0) {
            const matchedModel = findMatchingModel(provider.models, patterns);
            if (matchedModel) {
                return `${provider.id}:${matchedModel}`;
            }
        }

        // Fallback: use the first pattern as the model ID directly
        // This handles cases where the provider's models list might not be populated
        return `${provider.id}:${patterns[0]}`;
    }

    return null;
}

/**
 * Get memory-specific tool model (falls back to general tool model)
 */
export function getMemoryToolModel(): ToolModelResult {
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
