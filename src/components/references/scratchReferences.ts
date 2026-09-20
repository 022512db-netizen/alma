import { useCallback } from 'react';
import { useLocation } from 'react-router-dom';
import { useSWRConfig } from 'swr';
import { toast } from 'sonner';
import { useSetAtom } from 'jotai';
import { useI18n } from '@/hooks';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';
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
 *
 * The toast carries an "insert into the current prompt" action: most of the
 * time the thing just captured is wanted in the very next message, and the
 * trip to the tray to fetch it back was the whole cost (Been).
 */
export function useAddScratchReference() {
    const { t } = useI18n();
    const { mutate } = useSWRConfig();
    const threadId = useCurrentThreadId();
    const setPendingInsert = useSetAtom(pendingReferenceInsertAtom);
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
                toast.success(t('references.scratch.added'), {
                    // The excerpt IS the content here, not a hint: give it the
                    // full width and drop the button under it (Been).
                    className: 'alma-toast-stacked',
                    description: created.label,
                    action: {
                        label: t('references.scratch.insert'),
                        onClick: event => {
                            // Sonner remembers where focus came from when its
                            // button takes it, and hands focus BACK there the
                            // moment it leaves the toast. After a mouse
                            // selection that is the message scroller — so the
                            // @ landed in the draft while the caret went back
                            // to the list, and the person had to click the
                            // composer to type (Been). Let go of the button
                            // first: focus returns to the scroller now, and the
                            // composer's own focus then sticks.
                            event.currentTarget.blur();
                            setPendingInsert(makeReferenceInsert({ label: created.label, uri: created.uri, kind: 'scratch' }));
                        },
                    },
                });
                return created;
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
                return null;
            }
        },
        [t, mutate, threadId, setPendingInsert]
    );
}
