import { useCallback } from 'react';
import { useLocation } from 'react-router-dom';
import { useSWRConfig } from 'swr';
import { toast } from 'sonner';
import { useI18n } from '@/hooks';
import { referencesApiClient } from '@/services';
import type { ScratchReferenceKind, ScratchReferencePayload } from '@/lib/references/core';

/** SWR key of the scratch tray list — every capture surface revalidates it. */
export const SCRATCH_SWR_KEY = ['scratch-refs'] as const;

/** The thread whose page is open, from the route (undefined on Home / non-chat pages). */
export function useCurrentThreadId(): string | undefined {
    const location = useLocation();
    return location.pathname.startsWith('/chat/') ? location.pathname.slice(6) : undefined;
}

/**
 * The one entry point every capture surface uses: create the row, tell the
 * user it is on the table. Errors surface as a toast — a right-click menu has
 * no place of its own to report.
 */
export function useAddScratchReference() {
    const { t } = useI18n();
    const { mutate } = useSWRConfig();
    const threadId = useCurrentThreadId();
    return useCallback(
        async (input: {
            kind: ScratchReferenceKind;
            label?: string;
            payload: ScratchReferencePayload;
            workspaceId?: string | null;
            threadId?: string | null;
        }) => {
            try {
                const created = await referencesApiClient.createScratch({ ...input, threadId: input.threadId ?? threadId ?? null });
                void mutate(SCRATCH_SWR_KEY);
                toast.success(t('references.scratch.added'), { description: created.label });
                return created;
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
                return null;
            }
        },
        [t, mutate, threadId]
    );
}
