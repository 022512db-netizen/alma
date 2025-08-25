import { swrConfig } from '@/lib/swr-config';
import { apiClient } from '@/services';
import useSWR from 'swr';

export function useHealth() {
    const { data, error, mutate, isLoading, isValidating } = useSWR<{ status: string; timestamp: string }>(
        '/api/health',
        async () => {
            return await apiClient.health();
        },
        swrConfig
    );

    return {
        health: data,
        isLoading,
        isValidating,
        error,
        mutate,
    };
}
