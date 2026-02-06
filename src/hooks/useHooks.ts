import useSWR from 'swr';
import { useCallback } from 'react';
import { hooksApiClient, type HooksConfig, type HooksConfigResponse } from '@/services/hooksApiClient';

const HOOKS_KEY = '/api/hooks';

export function useHooks() {
    const { data, error, isLoading, mutate } = useSWR<HooksConfigResponse>(HOOKS_KEY, () => hooksApiClient.getHooksConfig(), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

    const updateConfig = useCallback(
        async (config: HooksConfig) => {
            const result = await hooksApiClient.updateHooksConfig(config);
            mutate({ config: result.config, configPath: data?.configPath ?? '' }, false);
            return result.config;
        },
        [mutate, data?.configPath]
    );

    const reload = useCallback(async () => {
        const result = await hooksApiClient.reloadHooks();
        mutate({ config: result.config, configPath: data?.configPath ?? '' }, false);
        return result.config;
    }, [mutate, data?.configPath]);

    return {
        config: data?.config ?? { hooks: {} },
        configPath: data?.configPath ?? '',
        isLoading,
        error,
        mutate,
        updateConfig,
        reload,
    };
}
