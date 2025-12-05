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

    // Consider loading if data hasn't been fetched yet
    const isActuallyLoading = isLoading || data === undefined;

    return {
        providers: data || [],
        isLoading: isActuallyLoading,
        isValidating,
        error,
        mutate,
    };
}
