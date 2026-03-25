/**
 * useModels - Hook for loading available models and default model
 */
import { useState, useEffect, useCallback } from 'react';
import { api, type Model } from '../api/client.js';

export function useModels(isConnected?: boolean) {
    const [models, setModels] = useState<Model[]>([]);
    const [defaultModel, setDefaultModel] = useState('');
    const [loading, setLoading] = useState(true);

    const refresh = useCallback(async () => {
        try {
            setLoading(true);
            const [modelList, defModel] = await Promise.all([api.listModels(), api.getDefaultModel()]);
            setModels(modelList);
            if (defModel) setDefaultModel(defModel);
        } catch {
            // Silently fail — server may not be ready yet
        } finally {
            setLoading(false);
        }
    }, []);

    // Fetch on mount
    useEffect(() => {
        refresh();
    }, [refresh]);

    // Re-fetch when connection is established (server may have been starting)
    useEffect(() => {
        if (isConnected) refresh();
    }, [isConnected, refresh]);

    return { models, defaultModel, loading, refresh };
}
