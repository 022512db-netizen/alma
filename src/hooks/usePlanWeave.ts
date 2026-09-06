import { useCallback } from 'react';
import useSWR from 'swr';
import { planApiClient, type PlanSnapshot, type PlanUpdateBroadcast } from '@/services/planApiClient';

export function isPlanUpdateForThread(update: PlanUpdateBroadcast, threadId?: string): boolean {
    return Boolean(threadId && update.threadId === threadId && (!update.snapshot.exists || update.snapshot.ownerThreadId === threadId));
}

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
            // A plan is stored in the workspace, but its progress belongs only
            // to the thread that created it. Never mirror it into siblings.
            if (isPlanUpdateForThread(update, threadId)) {
                void mutate(update.snapshot, { revalidate: false });
            }
        },
        [threadId, mutate]
    );

    return {
        planSnapshot: data ?? null,
        handlePlanUpdate,
    };
}
