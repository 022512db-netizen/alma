import { useCallback } from 'react';
import { ModelWithProvider } from '@/services';
import { settingsApiService } from '@/services/settingsApiService';
import { useSettings } from '@/hooks/useSettings';

export function useModelUsage() {
    const { settings } = useSettings();
    const recordModelUsage = useCallback(
        async (modelId: string) => {
            if (!settings) return;
            try {
                const newUsageHistory = {
                    ...settings.chat.modelUsageHistory,
                    [modelId]: Date.now(),
                };

                await settingsApiService.saveSettings({
                    ...settings,
                    chat: {
                        ...settings.chat,
                        modelUsageHistory: newUsageHistory,
                    },
                });
            } catch (error) {
                console.error('Failed to record model usage:', error);
            }
        },
        [settings]
    );

    const sortModelsByUsage = useCallback(
        (models: ModelWithProvider[]): ModelWithProvider[] => {
            if (!settings) return models;
            try {
                const usageHistory = settings.chat.modelUsageHistory;

                return [...models].sort((a, b) => {
                    const aUsage = usageHistory[`${a.providerId}:${a.id}`] || 0;
                    const bUsage = usageHistory[`${b.providerId}:${b.id}`] || 0;

                    // Sort by usage time (most recent first), then by name for unused models
                    if (aUsage === bUsage) {
                        return `${a.providerName} - ${a.name}`.localeCompare(`${b.providerName} - ${b.name}`);
                    }
                    return bUsage - aUsage;
                });
            } catch (error) {
                console.error('Failed to sort models by usage:', error);
                return models;
            }
        },
        [settings]
    );

    return {
        recordModelUsage,
        sortModelsByUsage,
    };
}
