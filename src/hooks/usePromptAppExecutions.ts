import useSWR from 'swr';
import { useCallback } from 'react';
import type { PromptAppExecution, ExecutePromptAppInput, ExecutePromptAppResult } from '@/types/prompt-app';
import { promptAppsApiClient } from '@/services/promptAppsApiClient';

export function usePromptAppExecutions(promptAppId: string | undefined, limit?: number) {
    const { data, error, isLoading, mutate } = useSWR<PromptAppExecution[]>(
        promptAppId ? `/api/prompt-apps/${promptAppId}/executions` : null,
        () => (promptAppId ? promptAppsApiClient.getPromptAppExecutions(promptAppId, limit) : Promise.reject()),
        {
            revalidateOnFocus: false,
        }
    );

    const executePromptApp = useCallback(
        async (input: ExecutePromptAppInput): Promise<ExecutePromptAppResult> => {
            if (!promptAppId) {
                throw new Error('No prompt app ID');
            }
            const result = await promptAppsApiClient.executePromptApp(promptAppId, input);
            mutate(current => (current ? [result.execution, ...current] : [result.execution]), false);
            return result;
        },
        [promptAppId, mutate]
    );

    const deleteExecution = useCallback(
        async (executionId: string) => {
            await promptAppsApiClient.deletePromptAppExecution(executionId);
            mutate(current => current?.filter(exec => exec.id !== executionId), false);
        },
        [mutate]
    );

    return {
        executions: data ?? [],
        isLoading,
        error,
        mutate,
        executePromptApp,
        deleteExecution,
    };
}
