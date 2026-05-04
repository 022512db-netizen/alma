import useSWR from 'swr';
import { activityRecorderApi } from '@/services/activityRecorderApiClient';

export function useActivitySuggestions() {
    const { data, error, isLoading, mutate } = useSWR<{ suggestions: string[] }>(
        '/api/activity-recorder/suggestions',
        async () => activityRecorderApi.getSuggestions(),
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
        refresh: () => mutate(activityRecorderApi.getSuggestions(true), { revalidate: false }),
    };
}
