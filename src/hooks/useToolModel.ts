import useSWR from 'swr';
import { apiClient } from '@/services';
import { swrConfig } from '@/lib/swr-config';

export interface ToolModelResult {
    model: string | null;
    isAutoDetected: boolean;
}

export function useToolModel() {
    const { data, error, mutate, isLoading, isValidating } = useSWR<ToolModelResult>(
        '/api/tool-model',
        async () => {
            return apiClient.getToolModel();
        },
        swrConfig
    );

    // Consider it loading if:
    // 1. SWR says it's loading (first fetch)
    // 2. Data is undefined (hasn't been fetched yet)
    // 3. Is validating and no data yet
    const isActuallyLoading = isLoading || data === undefined || (isValidating && data === undefined);

    return {
        toolModel: data?.model ?? null,
        isAutoDetected: data?.isAutoDetected ?? true,
        isLoading: isActuallyLoading,
        error,
        mutate,
    };
}

export function useMemoryToolModel() {
    const { data, error, mutate, isLoading, isValidating } = useSWR<ToolModelResult>(
        '/api/tool-model/memory',
        async () => {
            return apiClient.getMemoryToolModel();
        },
        swrConfig
    );

    const isActuallyLoading = isLoading || data === undefined || (isValidating && data === undefined);

    return {
        toolModel: data?.model ?? null,
        isAutoDetected: data?.isAutoDetected ?? true,
        isLoading: isActuallyLoading,
        error,
        mutate,
    };
}
