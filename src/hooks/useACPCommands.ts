import { swrConfig } from '@/lib/swr-config';
import { apiClient } from '@/services';
import type { ACPAvailableCommand } from '@/types/acp';
import useSWR from 'swr';

/**
 * Hook to fetch ACP available commands for a thread/provider session
 *
 * Commands are fetched once and cached. They are updated when:
 * - The thread or provider changes
 * - mutate() is called manually
 */
export function useACPCommands(threadId: string | null, providerId: string | null, isAcpProvider: boolean) {
    const shouldFetch = Boolean(threadId && providerId && isAcpProvider);

    const { data, error, mutate, isLoading, isValidating } = useSWR<ACPAvailableCommand[]>(
        shouldFetch ? `/api/threads/${threadId}/providers/${providerId}/acp-commands` : null,
        async () => {
            if (!threadId || !providerId) return [];
            const resp = await apiClient.getACPCommands(threadId, providerId);
            return resp.commands;
        },
        {
            ...swrConfig,
            // Don't poll - commands are updated via session notifications
            refreshInterval: 0,
            // Don't revalidate on focus
            revalidateOnFocus: false,
            // Don't revalidate on reconnect
            revalidateOnReconnect: false,
            // Always revalidate when mounted or key changes (thread/provider switch)
            revalidateOnMount: true,
            revalidateIfStale: true,
            // Don't use stale data while revalidating - always fetch fresh
            keepPreviousData: false,
            // Disable deduping to ensure fresh fetch on every key change
            dedupingInterval: 0,
        }
    );

    return {
        commands: data || [],
        isLoading,
        isValidating,
        error,
        mutate,
    };
}
