import { swrConfig } from '@/lib/swr-config';
import { apiClient, ProviderConfig } from '@/services';
import useSWR from 'swr';

export function useProviders() {
    const { data, error, mutate, isLoading, isValidating } = useSWR<ProviderConfig[]>(
        '/api/providers',
        async () => {
            const resp = await apiClient.getProviders();
            return resp;
        },
        swrConfig
    );

    return {
        providers: data || [],
        isLoading,
        isValidating,
        error,
        mutate,
    };
}
