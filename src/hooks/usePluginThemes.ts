/**
 * Hook for managing plugin themes
 */

import useSWR from 'swr';
import { pluginThemesApiClient, type PluginThemeInfo, type PluginThemesResponse } from '@/services/pluginThemesApiClient';
import { useCallback } from 'react';

export function usePluginThemes() {
    const { data, error, isLoading, mutate } = useSWR<PluginThemesResponse>('plugin-themes', () => pluginThemesApiClient.getThemes(), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

    const themes = data?.themes ?? [];
    const darkThemes = data?.darkThemes ?? [];
    const lightThemes = data?.lightThemes ?? [];
    const currentThemeId = data?.currentThemeId ?? null;

    const applyTheme = useCallback(
        async (themeId: string) => {
            try {
                await pluginThemesApiClient.applyTheme(themeId);
                mutate(); // Refresh data
            } catch (error) {
                console.error('Failed to apply plugin theme:', error);
                throw error;
            }
        },
        [mutate]
    );

    const clearTheme = useCallback(async () => {
        try {
            await pluginThemesApiClient.clearTheme();
            mutate(); // Refresh data
        } catch (error) {
            console.error('Failed to clear plugin theme:', error);
            throw error;
        }
    }, [mutate]);

    const refresh = useCallback(() => {
        mutate();
    }, [mutate]);

    return {
        themes,
        darkThemes,
        lightThemes,
        currentThemeId,
        isLoading,
        error,
        applyTheme,
        clearTheme,
        refresh,
    };
}

export type { PluginThemeInfo };
