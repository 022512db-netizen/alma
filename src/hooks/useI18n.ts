import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import i18next from '@/lib/i18n';

// Plain `t(key)` lookups (no options) are pure per (language, key), yet
// i18next re-runs key parsing, namespace/fallback resolution and interpolation
// on every call. A streaming assistant card calls `t()` ~60× per render and
// re-renders on every delta flush, which made `translate` a top-3 main-thread
// function while streaming (~0.5 s per 8 s in profiles). Cache the string
// results; anything with options (interpolation, counts, returnObjects, …)
// passes straight through.
const translationCache = new Map<string, string>();
const clearTranslationCache = () => translationCache.clear();
i18next.on('languageChanged', clearTranslationCache);
i18next.on('loaded', clearTranslationCache);
i18next.on('added', clearTranslationCache);
i18next.on('removed', clearTranslationCache);

export const useI18n = () => {
    const { t, i18n } = useTranslation();

    const cachedT = useMemo(() => {
        const wrapped = (key: unknown, ...rest: unknown[]) => {
            // `t(key, defaultValue, options)` is a legal i18next call; forward
            // every argument or the interpolation options get dropped.
            if (rest.length > 0 || typeof key !== 'string') {
                return (t as unknown as (k: unknown, ...r: unknown[]) => unknown)(key, ...rest);
            }
            const cacheKey = `${i18n.language}\u0000${key}`;
            const hit = translationCache.get(cacheKey);
            if (hit !== undefined) return hit;
            const value = (t as (k: string) => unknown)(key);
            if (typeof value === 'string') translationCache.set(cacheKey, value);
            return value;
        };
        return wrapped as unknown as typeof t;
    }, [t, i18n]);

    const changeLanguage = (lng: string) => {
        i18n.changeLanguage(lng);
    };

    const getCurrentLanguage = () => {
        return i18n.language;
    };

    const getSupportedLanguages = () => {
        return [
            { code: 'en', name: 'English' },
            { code: 'zh', name: '中文' },
            { code: 'ja', name: '日本語' },
        ];
    };

    return {
        t: cachedT,
        changeLanguage,
        getCurrentLanguage,
        getSupportedLanguages,
    };
};
