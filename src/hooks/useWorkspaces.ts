import useSWR from 'swr';
import { workspaceApiClient, Workspace } from '@/services/workspaceApiClient';

interface UseWorkspacesReturn {
    workspaces: Workspace[];
    isLoading: boolean;
    error: Error | null;
    mutate: () => void;
}

export function useWorkspaces(options?: { includeWorktrees?: boolean }): UseWorkspacesReturn {
    const includeWorktrees = options?.includeWorktrees ?? false;

    const { data, error, isLoading, mutate } = useSWR<Workspace[]>(
        ['workspaces', includeWorktrees],
        async () => {
            const workspaces = await workspaceApiClient.getWorkspaces({ includeWorktrees });
            return workspaces;
        },
        {
            revalidateOnFocus: false,
            dedupingInterval: 5000,
        }
    );

    return {
        workspaces: data ?? [],
        isLoading,
        error: error ?? null,
        mutate,
    };
}
