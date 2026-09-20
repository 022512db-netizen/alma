import { useCallback, useMemo } from 'react';
import { useSettings } from './useSettings';

const EMPTY: string[] = [];

/**
 * The user's starred models (`providerId:modelId`). Stored in settings so the
 * same stars show up in every picker and every window. `toggle` is
 * optimistic through `useSettings.updateSettings`.
 */
export function useFavoriteModels() {
    const { settings, updateSettings } = useSettings();
    const favorites = settings?.favoriteModels ?? EMPTY;
    const favoriteSet = useMemo(() => new Set(favorites), [favorites]);
    const isFavorite = useCallback((value: string) => favoriteSet.has(value), [favoriteSet]);
    const toggleFavorite = useCallback(
        async (value: string) => {
            if (!settings) return;
            const next = favoriteSet.has(value) ? favorites.filter(v => v !== value) : [...favorites, value];
            await updateSettings({ favoriteModels: next });
        },
        [settings, favorites, favoriteSet, updateSettings]
    );
    return { favorites, isFavorite, toggleFavorite, ready: !!settings };
}
