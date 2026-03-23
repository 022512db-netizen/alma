/**
 * useModels - Hook for loading available models and default model
 */
import { useState, useEffect, useCallback } from 'react';
import { api, type Model } from '../api/client.js';

export function useModels() {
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
      // Silently fail
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    refresh();
  }, [refresh]);

  return { models, defaultModel, loading, refresh };
}
