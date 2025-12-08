import useSWR from 'swr';
import { useCallback, useMemo } from 'react';
import type { PromptApp, CreatePromptAppInput, UpdatePromptAppInput } from '@/types/prompt-app';
import { promptAppsApiClient } from '@/services/promptAppsApiClient';

const PROMPT_APPS_KEY = '/api/prompt-apps';

export function usePromptApps() {
    const { data, error, isLoading, mutate } = useSWR<PromptApp[]>(PROMPT_APPS_KEY, () => promptAppsApiClient.getPromptApps(), {
        revalidateOnFocus: false,
    });

    const createPromptApp = useCallback(
        async (input: CreatePromptAppInput) => {
            const newApp = await promptAppsApiClient.createPromptApp(input);
            mutate(current => (current ? [...current, newApp] : [newApp]), false);
            return newApp;
        },
        [mutate]
    );

    const updatePromptApp = useCallback(
        async (id: string, input: UpdatePromptAppInput) => {
            const updatedApp = await promptAppsApiClient.updatePromptApp(id, input);
            mutate(current => current?.map(app => (app.id === id ? updatedApp : app)), false);
            return updatedApp;
        },
        [mutate]
    );

    const deletePromptApp = useCallback(
        async (id: string) => {
            await promptAppsApiClient.deletePromptApp(id);
            mutate(current => current?.filter(app => app.id !== id), false);
        },
        [mutate]
    );

    const reorderPromptApps = useCallback(
        async (orderedIds: string[]) => {
            // Optimistically update the cache first
            mutate(
                current => {
                    if (!current) return current;
                    const byId = new Map(current.map(app => [app.id, app]));
                    return orderedIds
                        .map((id, index) => {
                            const app = byId.get(id);
                            return app ? { ...app, sortOrder: index } : null;
                        })
                        .filter((app): app is PromptApp => app !== null);
                },
                { revalidate: false }
            );
            // Then save to server
            await promptAppsApiClient.reorderPromptApps(orderedIds);
        },
        [mutate]
    );

    const sortedApps = useMemo(() => (data ?? []).slice().sort((a, b) => a.sortOrder - b.sortOrder), [data]);

    const enabledApps = useMemo(() => sortedApps.filter(app => app.enabled), [sortedApps]);

    return {
        promptApps: sortedApps,
        enabledPromptApps: enabledApps,
        isLoading,
        error,
        mutate,
        createPromptApp,
        updatePromptApp,
        deletePromptApp,
        reorderPromptApps,
    };
}

export function usePromptApp(id: string | undefined) {
    const { data, error, isLoading, mutate } = useSWR<PromptApp>(
        id ? `/api/prompt-apps/${id}` : null,
        () => (id ? promptAppsApiClient.getPromptApp(id) : Promise.reject()),
        {
            revalidateOnFocus: false,
        }
    );

    return {
        promptApp: data,
        isLoading,
        error,
        mutate,
    };
}
