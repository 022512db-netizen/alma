import type { ProviderConfig, ModelWithProvider } from '@/types';

// Preferred tool models for each provider type (fast models that maintain quality)
const PREFERRED_TOOL_MODELS: Record<string, string[]> = {
    openai: ['gpt-4o-mini', 'gpt-4o-mini-2024-07-18'],
    anthropic: ['claude-3-5-haiku-20241022', 'claude-3-5-haiku-latest', 'claude-3-haiku-20240307'],
    google: ['gemini-2.0-flash', 'gemini-2.0-flash-exp', 'gemini-1.5-flash', 'gemini-1.5-flash-latest', 'gemini-1.5-flash-8b'],
};

// Provider type priority order for auto-detection
const PROVIDER_PRIORITY: Array<ProviderConfig['type']> = ['openai', 'anthropic', 'google', 'openrouter', 'custom'];

export function getAutoDetectedToolModel(providers: ProviderConfig[], models: ModelWithProvider[]): string | undefined {
    // Get enabled providers sorted by priority
    const enabledProviders = providers
        .filter(p => p.enabled && p.apiKey)
        .sort((a, b) => {
            const aIndex = PROVIDER_PRIORITY.indexOf(a.type);
            const bIndex = PROVIDER_PRIORITY.indexOf(b.type);
            return aIndex - bIndex;
        });

    for (const provider of enabledProviders) {
        const preferredModels = PREFERRED_TOOL_MODELS[provider.type];
        if (!preferredModels) continue;

        // Find enabled models for this provider
        const providerModels = models.filter(m => m.providerId === provider.id);

        // Find the first preferred model that's available
        for (const preferredModel of preferredModels) {
            const found = providerModels.find(m => m.id === preferredModel || m.name === preferredModel);
            if (found) {
                return `${provider.id}:${found.id}`;
            }
        }
    }

    return undefined;
}
