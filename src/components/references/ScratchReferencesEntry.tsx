import { useCallback, useEffect, useState } from 'react';
import useSWR, { useSWRConfig } from 'swr';
import { useSetAtom } from 'jotai';
import { toast } from 'sonner';
import { AtSign, CornerDownLeft, FileText, Film, Globe, Image as ImageIcon, Loader2, Paperclip, Trash2, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import { chatApiClient, referencesApiClient } from '@/services';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';
import { formatReferenceUri, type ScratchReference, type ScratchReferenceKind } from '@/lib/references/core';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog';
import { SCRATCH_SWR_KEY, useCurrentThreadId } from './scratchReferences';

/**
 * 「加入参考」— the temporary reference tray.
 *
 * Material the user wants on the table for the discussion at hand (a passage,
 * a file, an image, a web page, a media file) is captured here from wherever
 * it sits — file tree, message, browser — without copying it into the
 * composer one by one. The tray lives 30 minutes: the 参考 page lists what is
 * gathered, each row goes into the current question with one click, and a
 * row worth keeping is promoted to a real @ (snippet/file/kept copy). Expired
 * rows disappear from the tray; a chip already sent keeps showing as 参考已过期.
 */

const options = { dedupingInterval: 2000, revalidateOnFocus: false };
// Plain buttons: the density CSS inflates every non-icon <Button>, and these
// row verbs must stay one text line tall.
const ACTION_CLASS = 'flex h-6 items-center gap-1 rounded-md px-1.5 text-xs text-foreground transition-colors hover:bg-muted disabled:opacity-50';

const KIND_ICONS: Record<ScratchReferenceKind, typeof FileText> = {
    text: FileText,
    file: Paperclip,
    image: ImageIcon,
    web: Globe,
    media: Film,
};

/** Whole minutes left before `expiresAt`, never below 0; null when kept. */
function minutesLeft(ref: ScratchReference, now: number): number | null {
    if (!ref.expiresAt) return null;
    return Math.max(0, Math.ceil((new Date(ref.expiresAt).getTime() - now) / 60_000));
}

function ScratchRow({
    item,
    now,
    busy,
    onInsert,
    onPromote,
    onRemove,
}: {
    item: ScratchReference;
    now: number;
    busy: boolean;
    onInsert: () => void;
    onPromote: () => void;
    onRemove: () => void;
}) {
    const { t } = useI18n();
    const Icon = KIND_ICONS[item.kind];
    const left = minutesLeft(item, now);
    // What to show under the label: the passage itself, the page's address,
    // the original image/media address; a file's name already is the label.
    const detail =
        item.kind === 'text' ? item.payload.text || '' : item.kind === 'file' ? '' : item.payload.url || item.payload.filename || item.payload.path || '';
    // One row = one object on the table. The label carries the object, the
    // countdown carries the urgency; the three verbs (into the question, keep
    // as @, drop) only show on hover so the tray reads as a list, not a form.
    return (
        <li className="group -mx-3 flex items-start gap-2.5 rounded-lg px-3 py-2.5 transition-colors hover:bg-muted/50 motion-reduce:transition-none">
            <Icon size={14} className="mt-1 shrink-0 text-muted-foreground" />
            <div className="min-w-0 flex-1">
                <div className="flex items-baseline gap-2">
                    <span className="min-w-0 flex-1 truncate text-left text-sm text-foreground">{item.label}</span>
                    <span className={cn('shrink-0 text-xs tabular-nums', left !== null && left <= 3 ? 'text-red-500' : 'text-muted-foreground')}>
                        {left === null ? t('references.scratch.kept') : t('references.scratch.minutesLeft', { count: left })}
                    </span>
                </div>
                {detail ? <p className="mt-0.5 line-clamp-2 break-all text-left text-xs leading-5 text-muted-foreground">{detail}</p> : null}
                <div className="mt-1 flex items-center gap-1 opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 motion-reduce:transition-none">
                    <button type="button" className={ACTION_CLASS} disabled={busy} onClick={onInsert}>
                        <CornerDownLeft size={12} />
                        {t('references.scratch.insert')}
                    </button>
                    {!item.promotedUri && (
                        <button type="button" className={ACTION_CLASS} disabled={busy} onClick={onPromote}>
                            <AtSign size={12} />
                            {t('references.scratch.promote')}
                        </button>
                    )}
                    <button type="button" className={cn(ACTION_CLASS, 'text-muted-foreground')} disabled={busy} onClick={onRemove}>
                        <Trash2 size={12} />
                        {t('references.scratch.remove')}
                    </button>
                </div>
            </div>
        </li>
    );
}

/**
 * The tray's expiry reminder, mounted once per window: three minutes before a
 * row expires the server says so and the toast offers the only decision that
 * matters at that moment — keep it as an @. Lives apart from the entry so a
 * collapsed sidebar still gets the reminder.
 */
export function ScratchExpiryToasts() {
    const { t } = useI18n();
    const { mutate } = useSWRConfig();
    const threadId = useCurrentThreadId();
    const setPendingInsert = useSetAtom(pendingReferenceInsertAtom);
    useEffect(() => {
        return chatApiClient.addThreadListener(message => {
            if (message.type === 'scratch_refs_changed') {
                void mutate(SCRATCH_SWR_KEY);
                // Chips already on screen hold a cached resolve; an expiry or
                // promotion must reach them too, or history keeps saying
                // "expires in 2 min" about a row that is gone.
                const ids = (message.data as { ids?: string[] } | undefined)?.ids ?? [];
                for (const id of ids) void mutate(['reference-resolve', formatReferenceUri('scratch', id)]);
                return;
            }
            if (message.type !== 'scratch_ref_expiring') return;
            const data = message.data as { id: string; label: string };
            toast(t('references.scratch.expiringSoon', { label: data.label }), {
                id: `scratch-expiring-${data.id}`,
                description: t('references.scratch.expiringHint'),
                duration: 60_000,
                action: {
                    label: t('references.scratch.promote'),
                    onClick: () => {
                        void referencesApiClient
                            .promoteScratch(data.id, threadId)
                            .then(result => {
                                setPendingInsert(makeReferenceInsert({ label: result.label, uri: result.uri, kind: 'scratch' }));
                                toast.success(t('references.scratch.promoted'), { description: result.label });
                                void mutate(SCRATCH_SWR_KEY);
                            })
                            .catch(err => toast.error(err instanceof Error ? err.message : String(err)));
                    },
                },
            });
        });
    }, [t, mutate, threadId, setPendingInsert]);
    return null;
}

export function ScratchReferencesEntry() {
    const { t } = useI18n();
    const threadId = useCurrentThreadId();
    const setPendingInsert = useSetAtom(pendingReferenceInsertAtom);
    const [open, setOpen] = useState(false);
    const [busyId, setBusyId] = useState<string | null>(null);
    const [now, setNow] = useState(() => Date.now());
    const { data, mutate } = useSWR(SCRATCH_SWR_KEY, () => referencesApiClient.listScratch(), options);
    const items = data ?? [];

    // The countdown is the tray's whole point; tick it while the page is open.
    useEffect(() => {
        if (!open) return;
        setNow(Date.now());
        const timer = setInterval(() => setNow(Date.now()), 15_000);
        return () => clearInterval(timer);
    }, [open]);

    const insert = useCallback(
        (item: ScratchReference) => {
            setPendingInsert(makeReferenceInsert({ label: item.label, uri: item.uri, kind: 'scratch' }));
            setOpen(false);
        },
        [setPendingInsert]
    );

    const promote = useCallback(
        async (item: ScratchReference) => {
            if (busyId) return;
            setBusyId(item.id);
            try {
                const result = await referencesApiClient.promoteScratch(item.id, threadId);
                await mutate();
                toast.success(t('references.scratch.promoted'), { description: result.label });
            } catch (err) {
                const msg = err instanceof Error ? err.message : String(err);
                toast.error(/thread/i.test(msg) && !threadId ? t('references.scratch.noThread') : msg);
            } finally {
                setBusyId(null);
            }
        },
        [busyId, threadId, mutate, t]
    );

    const remove = useCallback(
        async (item: ScratchReference) => {
            if (busyId) return;
            setBusyId(item.id);
            try {
                await referencesApiClient.deleteScratch(item.id);
                await mutate();
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
            } finally {
                setBusyId(null);
            }
        },
        [busyId, mutate]
    );

    return (
        <>
            {/* Same geometry as TimeCluesEntry: the two sit one under the other
                in every sidebar mode. */}
            <div className="shrink-0 px-2 pb-1">
                <button
                    type="button"
                    onClick={() => setOpen(true)}
                    className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
                >
                    <Paperclip size={14} className="shrink-0" />
                    <span className="min-w-0 flex-1 truncate">{t('references.scratch.title')}</span>
                    {items.length > 0 && (
                        <span
                            className="shrink-0 rounded-full bg-muted px-1.5 text-[10px] tabular-nums leading-4 text-foreground"
                            aria-label={t('references.scratch.countBadge', { count: items.length })}
                        >
                            {items.length}
                        </span>
                    )}
                </button>
            </div>
            <Dialog open={open} onOpenChange={setOpen}>
                <DialogContent className="mt-[9vh] flex max-h-[82vh] max-w-[600px] flex-col self-start overflow-hidden">
                    <div className="flex shrink-0 items-start justify-between gap-4 px-6 pb-2 pt-5">
                        <div>
                            <DialogTitle className="text-base font-semibold">{t('references.scratch.title')}</DialogTitle>
                            <DialogDescription className="mt-1 text-xs leading-relaxed">{t('references.scratch.description')}</DialogDescription>
                        </div>
                        <Button variant="ghost" size="icon-xs" aria-label={t('common.close')} onClick={() => setOpen(false)}>
                            <X size={16} />
                        </Button>
                    </div>
                    <div className="min-h-0 flex-1 overflow-y-auto px-6 pb-5">
                        {items.length === 0 ? (
                            <p className="py-6 text-center text-xs leading-relaxed text-muted-foreground">{t('references.scratch.empty')}</p>
                        ) : (
                            <ul className="space-y-0.5 py-1">
                                {items.map(item => (
                                    <ScratchRow
                                        key={item.id}
                                        item={item}
                                        now={now}
                                        busy={busyId === item.id}
                                        onInsert={() => insert(item)}
                                        onPromote={() => void promote(item)}
                                        onRemove={() => void remove(item)}
                                    />
                                ))}
                            </ul>
                        )}
                        {busyId ? <Loader2 size={14} className="mx-auto mt-2 animate-spin text-muted-foreground" /> : null}
                    </div>
                </DialogContent>
            </Dialog>
        </>
    );
}
