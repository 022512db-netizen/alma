import { swrConfig } from '@/lib/swr-config';
import { apiClient, ModelWithProvider } from '@/services';
import { useMemo } from 'react';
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

    // Stable reference: `data || []` hands out a fresh [] on any render where SWR
    // `data` is momentarily undefined (revalidation), cascading into unstable
    // `models` props downstream. Memoize the fallback.
    const models = useMemo(() => data ?? [], [data]);

    return {
        models,
        isLoading: isActuallyLoading,
        isValidating,
        error,
        mutate,
    };
}
