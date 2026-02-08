import { useEffect } from 'react';
import useSWR from 'swr';
import { workspaceApiClient, Workspace } from '@/services/workspaceApiClient';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import { BroadcastMessage } from '@/services';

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

    useEffect(() => {
        const unsubscribe = chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type === 'workspace_created' || message.type === 'workspace_updated' || message.type === 'workspace_deleted') {
                mutate();
            }
        });
        return unsubscribe;
    }, [mutate]);

    return {
        workspaces: data ?? [],
        isLoading,
        error: error ?? null,
        mutate,
    };
}
