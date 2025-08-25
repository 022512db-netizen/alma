import { swrConfig } from '@/lib/swr-config';
import { apiClient } from '@/services';
import useSWR from 'swr';

export function useProviderModels(providerId: string | null) {
    const { data, error, mutate, isLoading, isValidating } = useSWR<string[]>(
        providerId ? `/api/providers/${providerId}/models` : null,
        async () => {
            const resp = await apiClient.getProviderModels(providerId || '');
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
