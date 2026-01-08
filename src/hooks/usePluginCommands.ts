import { swrConfig } from '@/lib/swr-config';
import useSWR from 'swr';

/**
 * Plugin command from the backend
 */
export interface PluginCommand {
    id: string;
    pluginId: string;
    title?: string;
    description?: string;
}

/**
 * Hook to fetch all registered plugin commands
 *
 * Commands are fetched once and cached. They are updated when:
 * - The page is refreshed
 * - mutate() is called manually
 */
export function usePluginCommands() {
    const { data, error, mutate, isLoading, isValidating } = useSWR<PluginCommand[]>(
        'plugin-commands',
        async () => {
            if (typeof window === 'undefined' || !window.pluginCommands) {
                return [];
            }
            return window.pluginCommands.getAll();
        },
        {
            ...swrConfig,
            // Refresh every 5 seconds to pick up newly registered commands
            refreshInterval: 5000,
            // Revalidate on focus to get latest commands
            revalidateOnFocus: true,
            revalidateOnMount: true,
            revalidateIfStale: true,
        }
    );

    const executeCommand = async (commandId: string, ...args: unknown[]) => {
        if (typeof window === 'undefined' || !window.pluginCommands) {
            throw new Error('Plugin commands API not available');
        }
        return window.pluginCommands.execute(commandId, ...args);
    };

    return {
        commands: data || [],
        isLoading,
        isValidating,
        error,
        mutate,
        executeCommand,
    };
}
