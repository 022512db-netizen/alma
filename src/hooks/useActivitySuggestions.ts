import useSWR from 'swr';
import { useTranslation } from 'react-i18next';
import { activityRecorderApi } from '@/services/activityRecorderApiClient';

export function useActivitySuggestions() {
    // The suggestions come out in the UI language; a language change refetches.
    const { i18n } = useTranslation();
    const lang = i18n.language;
    const { data, error, isLoading, mutate } = useSWR<{ suggestions: string[] }>(
        ['/api/activity-recorder/suggestions', lang],
        async () => activityRecorderApi.getSuggestions(false, lang),
        {
            revalidateOnFocus: false,
            revalidateOnReconnect: false,
            dedupingInterval: 5 * 60 * 1000,
            shouldRetryOnError: false,
        }
    );

    return {
        suggestions: data?.suggestions ?? [],
        isLoading,
        error,
        refresh: () => mutate(activityRecorderApi.getSuggestions(true, lang), { revalidate: false }),
    };
}
