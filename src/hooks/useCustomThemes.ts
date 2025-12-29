import useSWR from 'swr';
import { customThemesApiClient, type CustomTheme, type CreateCustomThemeInput, type UpdateCustomThemeInput } from '@/services/customThemesApiClient';
import { useCallback } from 'react';

/**
 * Hook for managing custom themes
 */
export function useCustomThemes() {
    const {
        data: themes,
        error,
        isLoading,
        mutate,
    } = useSWR<CustomTheme[]>(['custom-themes'], () => customThemesApiClient.getCustomThemes(), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

    const createTheme = useCallback(
        async (data: CreateCustomThemeInput): Promise<CustomTheme> => {
            const newTheme = await customThemesApiClient.createCustomTheme(data);
            await mutate();
            return newTheme;
        },
        [mutate]
    );

    const updateTheme = useCallback(
        async (id: string, data: UpdateCustomThemeInput): Promise<CustomTheme> => {
            const updatedTheme = await customThemesApiClient.updateCustomTheme(id, data);
            await mutate();
            return updatedTheme;
        },
        [mutate]
    );

    const deleteTheme = useCallback(
        async (id: string): Promise<void> => {
            await customThemesApiClient.deleteCustomTheme(id);
            await mutate();
        },
        [mutate]
    );

    const refreshThemes = useCallback(async () => {
        await mutate();
    }, [mutate]);

    return {
        themes: themes ?? [],
        isLoading,
        error,
        createTheme,
        updateTheme,
        deleteTheme,
        refreshThemes,
    };
}
