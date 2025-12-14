import useSWR from 'swr';
import { useCallback, useMemo } from 'react';
import type { Prompt, CreatePromptInput, UpdatePromptInput } from '@/types/prompt';
import { promptsApiClient } from '@/services/promptsApiClient';

const PROMPTS_KEY = '/api/prompts';

export function usePrompts() {
    const { data, error, isLoading, mutate } = useSWR<Prompt[]>(PROMPTS_KEY, () => promptsApiClient.getPrompts(), {
        revalidateOnFocus: true,
    });

    const createPrompt = useCallback(
        async (input: CreatePromptInput) => {
            const newPrompt = await promptsApiClient.createPrompt(input);
            mutate(current => (current ? [...current, newPrompt] : [newPrompt]), false);
            return newPrompt;
        },
        [mutate]
    );

    const updatePrompt = useCallback(
        async (id: string, input: UpdatePromptInput) => {
            const updatedPrompt = await promptsApiClient.updatePrompt(id, input);
            mutate(current => current?.map(p => (p.id === id ? updatedPrompt : p)), false);
            return updatedPrompt;
        },
        [mutate]
    );

    const deletePrompt = useCallback(
        async (id: string) => {
            await promptsApiClient.deletePrompt(id);
            mutate(current => current?.filter(p => p.id !== id), false);
        },
        [mutate]
    );

    const reorderPrompts = useCallback(
        async (orderedIds: string[]) => {
            // Optimistically update the cache first
            mutate(
                current => {
                    if (!current) return current;
                    const byId = new Map(current.map(p => [p.id, p]));
                    return orderedIds
                        .map((id, index) => {
                            const prompt = byId.get(id);
                            return prompt ? { ...prompt, sortOrder: index } : null;
                        })
                        .filter((p): p is Prompt => p !== null);
                },
                { revalidate: false }
            );
            // Save to server then revalidate to sync with other windows
            await promptsApiClient.reorderPrompts(orderedIds);
            mutate();
        },
        [mutate]
    );

    const sortedPrompts = useMemo(() => (data ?? []).slice().sort((a, b) => a.sortOrder - b.sortOrder), [data]);

    return {
        prompts: sortedPrompts,
        isLoading,
        error,
        mutate,
        createPrompt,
        updatePrompt,
        deletePrompt,
        reorderPrompts,
    };
}
