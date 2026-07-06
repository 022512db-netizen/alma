import { useCallback } from 'react';
import useSWR from 'swr';
import { planApiClient, type PlanSnapshot, type PlanUpdateBroadcast } from '@/services/planApiClient';

/**
 * Live view of the workspace plan (Plan Weave) for a thread.
 * Fetches once via SWR and then applies `plan_update` WebSocket broadcasts
 * pushed by the server whenever the `alma plan` CLI mutates the plan.
 */
export function usePlanWeave(threadId?: string) {
    const { data, mutate } = useSWR<PlanSnapshot>(threadId ? ['plan-weave', threadId] : null, () => planApiClient.getPlan(threadId!), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

    const handlePlanUpdate = useCallback(
        (update: PlanUpdateBroadcast) => {
            if (!update?.snapshot) return;
            // Apply if the broadcast targets this thread, or the same workspace
            // (plans are workspace-scoped; sibling threads share them).
            const matchesThread = !!threadId && update.threadId === threadId;
            const matchesWorkspace = !!data?.workspacePath && update.workspacePath === data.workspacePath;
            if (matchesThread || matchesWorkspace) {
                void mutate(update.snapshot, { revalidate: false });
            }
        },
        [threadId, data?.workspacePath, mutate]
    );

    return {
        planSnapshot: data ?? null,
        handlePlanUpdate,
    };
}
