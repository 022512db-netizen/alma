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

    // Consider loading if data hasn't been fetched yet
    const isActuallyLoading = isLoading || data === undefined;

    return {
        models: data || [],
        isLoading: isActuallyLoading,
        isValidating,
        error,
        mutate,
    };
}
