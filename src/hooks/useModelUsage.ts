import { useCallback } from 'react';
import { settingsManager } from '@/lib/settings';
import { ModelWithProvider } from '@/services';

export function useModelUsage() {
    const recordModelUsage = useCallback(async (modelId: string) => {
        try {
            const settings = await settingsManager.getSettings();
            const newUsageHistory = {
                ...settings.chat.modelUsageHistory,
                [modelId]: Date.now(),
            };

            await settingsManager.updateSettings({
                chat: {
                    ...settings.chat,
                    modelUsageHistory: newUsageHistory,
                },
            });
        } catch (error) {
            console.error('Failed to record model usage:', error);
        }
    }, []);

    const sortModelsByUsage = useCallback(async (models: ModelWithProvider[]): Promise<ModelWithProvider[]> => {
        try {
            const settings = await settingsManager.getSettings();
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
    }, []);

    const getMostRecentModel = useCallback(async (models: ModelWithProvider[]): Promise<string | null> => {
        if (models.length === 0) return null;

        try {
            const settings = await settingsManager.getSettings();
            const usageHistory = settings.chat.modelUsageHistory;

            let mostRecentModel: string | null = null;
            let mostRecentTime = 0;

            models.forEach(model => {
                const modelKey = `${model.providerId}:${model.id}`;
                const usageTime = usageHistory[modelKey] || 0;
                if (usageTime > mostRecentTime) {
                    mostRecentTime = usageTime;
                    mostRecentModel = modelKey;
                }
            });

            // If no model has been used before, return null to let component handle default
            return mostRecentModel;
        } catch (error) {
            console.error('Failed to get most recent model:', error);
            return null;
        }
    }, []);

    return {
        recordModelUsage,
        sortModelsByUsage,
        getMostRecentModel,
    };
}
