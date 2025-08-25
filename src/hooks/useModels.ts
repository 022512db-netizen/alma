import { swrConfig } from '@/lib/swr-config';
import { apiClient, ModelWithProvider } from '@/services';
import useSWR from 'swr';

export function useModels() {
    const { data, error, mutate, isLoading, isValidating } = useSWR<ModelWithProvider[]>(
        '/api/models',
        async () => {
            const resp = await apiClient.getModels();
            return resp.data;
        },
        swrConfig
    );

    return {
        models: data || [],
        isLoading,
        isValidating,
        error,
        mutate,
    };
}
