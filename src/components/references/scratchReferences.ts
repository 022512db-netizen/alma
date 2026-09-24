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
 * Enter confirms the toast's "insert" action while it is up (Been: 回车就是确认).
 * Focus is not moved onto the button: after a capture the composer usually
 * holds it, and keys typed into a button would be lost. Enter is taken only
 * where it would otherwise do nothing — an empty composer, or a page area
 * that is not a field. Focus inside a web page or frame never reaches this
 * window's key handler, so there the button itself takes focus.
 */
function bindEnterToToastAction(toastClass: string, confirm: () => void): () => void {
    const onKeyDown = (e: KeyboardEvent) => {
        if (e.key !== 'Enter' || e.shiftKey || e.altKey || e.metaKey || e.ctrlKey || e.isComposing || e.keyCode === 229) return;
        const active = document.activeElement as HTMLElement | null;
        // A focused button (the toast's own included) keeps its own Enter.
        if (active?.closest('button, a, [role="dialog"], [role="menu"], [role="listbox"]')) return;
        const typing = active?.isContentEditable || (active && /^(INPUT|TEXTAREA|SELECT)$/.test(active.tagName));
        if (typing) {
            const emptyComposer = active instanceof HTMLTextAreaElement && active.closest('[data-slot="prompt-input"]') && active.value.trim() === '';
            if (!emptyComposer) return;
        }
        e.preventDefault();
        e.stopPropagation();
        confirm();
    };
    window.addEventListener('keydown', onKeyDown, true);
    requestAnimationFrame(() => {
        const active = document.activeElement;
        if (active && /^(WEBVIEW|IFRAME)$/.test(active.tagName)) {
            document.querySelector<HTMLButtonElement>(`.${toastClass} [data-button]`)?.focus({ preventScroll: true });
        }
    });
    return () => window.removeEventListener('keydown', onKeyDown, true);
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
                const toastClass = `alma-scratch-added-${created.id}`;
                const insert = () => setPendingInsert(makeReferenceInsert({ label: created.label, uri: created.uri, kind: 'scratch' }));
                let unbind = () => {};
                const toastId = toast.success(t('references.scratch.added'), {
                    // The excerpt IS the content here, not a hint: give it the
                    // full width and drop the button under it (Been).
                    // alma-toast-enter marks the button Enter confirms.
                    className: `alma-toast-stacked alma-toast-enter ${toastClass}`,
                    description: created.label,
                    onDismiss: () => unbind(),
                    onAutoClose: () => unbind(),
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
                            unbind();
                            insert();
                        },
                    },
                });
                unbind = bindEnterToToastAction(toastClass, () => {
                    unbind();
                    insert();
                    toast.dismiss(toastId);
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
