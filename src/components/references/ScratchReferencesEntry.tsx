import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent } from 'react';
import useSWR, { useSWRConfig } from 'swr';
import { useSetAtom } from 'jotai';
import { toast } from 'sonner';
import { AtSign, Check, CornerDownLeft, FileText, Film, Globe, Image as ImageIcon, Loader2, Paperclip, Search, Trash2, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import { chatApiClient, referencesApiClient } from '@/services';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';
import { formatReferenceUri, SCRATCH_REFERENCE_LIMIT, type ScratchReference, type ScratchReferenceKind } from '@/lib/references/core';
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

/**
 * What to show under the label: the passage itself, the page's address, the
 * original image/media address; a file's name already is the label.
 */
function detailOf(item: ScratchReference): string {
    return item.kind === 'text' ? item.payload.text || '' : item.kind === 'file' ? '' : item.payload.url || item.payload.filename || item.payload.path || '';
}

/** Whole minutes left before `expiresAt`, never below 0; null when kept. */
function minutesLeft(ref: ScratchReference, now: number): number | null {
    if (!ref.expiresAt) return null;
    return Math.max(0, Math.ceil((new Date(ref.expiresAt).getTime() - now) / 60_000));
}

function ScratchRow({
    item,
    now,
    busy,
    selected,
    active,
    inserted,
    onActivate,
    onToggle,
    onInsert,
    onPromote,
    onRemove,
}: {
    item: ScratchReference;
    now: number;
    busy: boolean;
    selected: boolean;
    /** The row Enter acts on; follows the pointer and the arrow keys. */
    active: boolean;
    inserted: boolean;
    onActivate: () => void;
    onToggle: () => void;
    onInsert: () => void;
    onPromote: () => void;
    onRemove: () => void;
}) {
    const { t } = useI18n();
    const Icon = KIND_ICONS[item.kind];
    const left = minutesLeft(item, now);
    const detail = detailOf(item);
    // One row = one object on the table. The label carries the object, the
    // countdown carries the urgency; the three verbs (into the question, keep
    // as @, drop) only show on hover so the tray reads as a list, not a form.
    // Clicking the row itself ticks it for a batch insert — the kind icon turns
    // into the check so the list gains no checkbox column until one is needed.
    //
    // The whole <li> is the click target and the checkbox button simply lets
    // its click bubble up: the row is one thing, so its padding, its gaps and
    // its detail line all tick it. Only the three verbs stop the bubble.
    // (Been: a quick click on the lower part of a row "did nothing" — the
    // hidden verb bar sat there, hit-testable at opacity 0, and ate the
    // click; a click under the label even fired the invisible 加入.)
    const verb = (fn: () => void) => (e: MouseEvent) => {
        e.stopPropagation();
        fn();
    };
    return (
        <li
            onClick={onToggle}
            onMouseMove={active ? undefined : onActivate}
            data-active={active || undefined}
            className={cn(
                'group -mx-3 flex cursor-default items-start gap-2.5 rounded-lg px-3 py-2.5 transition-colors motion-reduce:transition-none',
                selected ? 'bg-muted/70' : active && 'bg-muted/50'
            )}
        >
            <button
                type="button"
                role="checkbox"
                aria-checked={selected}
                aria-label={t(selected ? 'references.scratch.deselect' : 'references.scratch.select')}
                className={cn(
                    'mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-md transition-colors motion-reduce:transition-none',
                    selected ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                )}
            >
                {selected ? <Check size={12} strokeWidth={2.5} /> : <Icon size={14} />}
            </button>
            <div className="min-w-0 flex-1">
                <div className="flex items-baseline gap-2">
                    <span className="min-w-0 flex-1 truncate text-left text-sm text-foreground">{item.label}</span>
                    {inserted ? (
                        <span className="flex shrink-0 items-center gap-1 text-xs text-muted-foreground">
                            <Check size={11} />
                            {t('references.scratch.inserted')}
                        </span>
                    ) : null}
                    <span className={cn('shrink-0 text-xs tabular-nums', left !== null && left <= 3 ? 'text-red-500' : 'text-muted-foreground')}>
                        {left === null ? t('references.scratch.kept') : t('references.scratch.minutesLeft', { count: left })}
                    </span>
                </div>
                {detail ? <p className="mt-0.5 line-clamp-2 break-all text-left text-xs leading-5 text-muted-foreground">{detail}</p> : null}
                {/* The verbs keep their line so the row never jumps, but only
                    what can be seen can be clicked: `visibility` flips once the
                    fade has finished, so a click that lands before the bar shows
                    (or while it is still fading in) goes to the row and ticks it
                    instead of firing a verb nobody saw. */}
                <div className="invisible mt-1 flex items-center gap-1 opacity-0 [transition:opacity_150ms,visibility_0s_150ms] group-data-[active]:visible group-data-[active]:opacity-100 group-focus-within:visible group-focus-within:opacity-100 motion-reduce:transition-none">
                    <button type="button" className={ACTION_CLASS} disabled={busy} onClick={verb(onInsert)}>
                        <CornerDownLeft size={12} />
                        {t('references.scratch.insert')}
                    </button>
                    {!item.promotedUri && (
                        <button type="button" className={ACTION_CLASS} disabled={busy} onClick={verb(onPromote)}>
                            <AtSign size={12} />
                            {t('references.scratch.promote')}
                        </button>
                    )}
                    <button type="button" className={cn(ACTION_CLASS, 'text-muted-foreground')} disabled={busy} onClick={verb(onRemove)}>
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
                // It stays a full minute, so it needs a way out besides
                // waiting it off (Been).
                closeButton: true,
                className: 'alma-toast-closable',
                action: {
                    label: t('references.scratch.promote'),
                    onClick: event => {
                        // Let go of the toast's button before the @ lands, or
                        // sonner hands focus back to where it came from (the
                        // message list) instead of leaving it in the composer
                        // — see useAddScratchReference.
                        event.currentTarget.blur();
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
    const [query, setQuery] = useState('');
    const [selectedIds, setSelectedIds] = useState<string[]>([]);
    // Rows put into the draft while this dialog has been open. The dialog stays
    // up after an insert (closing it made the user travel back to reopen it for
    // the next row), so the row itself has to say it went in.
    const [insertedIds, setInsertedIds] = useState<string[]>([]);
    const [activeIndex, setActiveIndex] = useState(0);
    const searchRef = useRef<HTMLInputElement>(null);
    const listRef = useRef<HTMLUListElement>(null);
    const { data, mutate } = useSWR(SCRATCH_SWR_KEY, () => referencesApiClient.listScratch(), options);
    const items = useMemo(() => data ?? [], [data]);

    const visibleItems = useMemo(() => {
        const q = query.trim().toLowerCase();
        if (!q) return items;
        return items.filter(item => item.label.toLowerCase().includes(q) || detailOf(item).toLowerCase().includes(q));
    }, [items, query]);
    // A row that expired or was removed drops out of the selection too.
    const selectedItems = useMemo(
        () => selectedIds.map(id => items.find(item => item.id === id)).filter((x): x is ScratchReference => Boolean(x)),
        [selectedIds, items]
    );

    // Opening lands in the filter, so the keyboard (↑/↓/Enter) works on the
    // list at once instead of on the sidebar button that opened it.
    useEffect(() => {
        if (!open) return;
        const timer = setTimeout(() => searchRef.current?.focus(), 0);
        return () => clearTimeout(timer);
    }, [open]);

    // A new filter starts the keyboard back at its first match.
    useEffect(() => setActiveIndex(0), [query, open]);

    // Per-visit state: the filter, the ticks and the "added" marks belong to
    // one opening of the tray.
    useEffect(() => {
        if (open) return;
        setQuery('');
        setSelectedIds([]);
        setInsertedIds([]);
    }, [open]);

    // The countdown is the tray's whole point; tick it while the page is open.
    useEffect(() => {
        if (!open) return;
        setNow(Date.now());
        const timer = setInterval(() => setNow(Date.now()), 15_000);
        return () => clearInterval(timer);
    }, [open]);

    // A single insert leaves the tray open (Been: closing it on every add
    // meant a trip back to the sidebar per reference), so the composer must
    // not take focus — see PendingReferenceInsert.keepFocus.
    const insert = useCallback(
        (item: ScratchReference) => {
            setPendingInsert(makeReferenceInsert({ label: item.label, uri: item.uri, kind: 'scratch' }, { keepFocus: true }));
            setInsertedIds(prev => (prev.includes(item.id) ? prev : [...prev, item.id]));
            setSelectedIds(prev => prev.filter(id => id !== item.id));
        },
        [setPendingInsert]
    );

    const toggle = useCallback(
        (item: ScratchReference) => {
            setSelectedIds(prev => {
                if (prev.includes(item.id)) return prev.filter(id => id !== item.id);
                if (prev.length >= SCRATCH_REFERENCE_LIMIT) {
                    toast.error(t('references.scratch.limit'));
                    return prev;
                }
                return [...prev, item.id];
            });
        },
        [t]
    );

    // The batch goes over as ONE request: the composer lays the tokens down in
    // a single pass (see PendingReferenceInsert.extraTokens). Then the tray
    // closes — a batch is the "I'm done gathering" gesture.
    const insertSelected = useCallback(() => {
        const [first, ...rest] = selectedItems.map(item => ({ label: item.label, uri: item.uri, kind: 'scratch' as const }));
        if (!first) return;
        setPendingInsert(makeReferenceInsert(first, { extraTokens: rest }));
        setOpen(false);
    }, [selectedItems, setPendingInsert]);

    // Keyboard (Been: 回车就进入对话框): ↑/↓ move the active row, Enter sends
    // the ticked rows — or, with none ticked, the active one — into the
    // question and closes the tray so the composer can be typed in right away.
    // A focused button keeps its own Enter/Space.
    const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
        if (e.nativeEvent.isComposing || e.keyCode === 229) return;
        if ((e.target as HTMLElement).closest('button')) return;
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
            if (visibleItems.length === 0) return;
            e.preventDefault();
            const step = e.key === 'ArrowDown' ? 1 : -1;
            const next = (activeIndex + step + visibleItems.length) % visibleItems.length;
            setActiveIndex(next);
            listRef.current?.children[next]?.scrollIntoView({ block: 'nearest' });
            return;
        }
        if (e.key !== 'Enter' || e.shiftKey || e.altKey) return;
        if (selectedItems.length > 0) {
            e.preventDefault();
            insertSelected();
            return;
        }
        const item = visibleItems[activeIndex];
        if (!item) return;
        e.preventDefault();
        setPendingInsert(makeReferenceInsert({ label: item.label, uri: item.uri, kind: 'scratch' }));
        setOpen(false);
    };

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
                    <div className="contents" onKeyDown={onKeyDown}>
                        <div className="flex shrink-0 items-start justify-between gap-4 px-6 pb-2 pt-5">
                            <div>
                                <DialogTitle className="text-base font-semibold">{t('references.scratch.title')}</DialogTitle>
                                <DialogDescription className="mt-1 text-xs leading-relaxed">{t('references.scratch.description')}</DialogDescription>
                            </div>
                            <Button variant="ghost" size="icon-xs" aria-label={t('common.close')} onClick={() => setOpen(false)}>
                                <X size={16} />
                            </Button>
                        </div>
                        {items.length > 0 ? (
                            <div className="flex shrink-0 items-center gap-2 px-6 pb-2">
                                <div className="flex h-8 flex-1 items-center gap-2 rounded-md border border-border/60 bg-muted/30 px-2.5 focus-within:border-border">
                                    <Search size={13} className="shrink-0 text-muted-foreground" />
                                    <input
                                        ref={searchRef}
                                        type="text"
                                        value={query}
                                        onChange={e => setQuery(e.target.value)}
                                        placeholder={t('references.scratch.searchPlaceholder')}
                                        aria-label={t('references.scratch.searchPlaceholder')}
                                        className="min-w-0 flex-1 bg-transparent text-sm text-foreground outline-none placeholder:text-muted-foreground"
                                    />
                                    {query ? (
                                        <button
                                            type="button"
                                            aria-label={t('common.clear')}
                                            onClick={() => setQuery('')}
                                            className="shrink-0 text-muted-foreground hover:text-foreground"
                                        >
                                            <X size={12} />
                                        </button>
                                    ) : null}
                                </div>
                            </div>
                        ) : null}
                        <div className="min-h-0 flex-1 overflow-y-auto px-6 pb-4">
                            {items.length === 0 ? (
                                <p className="py-6 text-center text-xs leading-relaxed text-balance text-muted-foreground">{t('references.scratch.empty')}</p>
                            ) : visibleItems.length === 0 ? (
                                <p className="py-6 text-center text-xs leading-relaxed text-muted-foreground">
                                    {t('references.scratch.noMatch', { query: query.trim() })}
                                </p>
                            ) : (
                                <ul ref={listRef} className="space-y-0.5 py-1">
                                    {visibleItems.map((item, index) => (
                                        <ScratchRow
                                            key={item.id}
                                            item={item}
                                            now={now}
                                            busy={busyId === item.id}
                                            selected={selectedIds.includes(item.id)}
                                            active={index === activeIndex}
                                            onActivate={() => setActiveIndex(index)}
                                            inserted={insertedIds.includes(item.id)}
                                            onToggle={() => toggle(item)}
                                            onInsert={() => insert(item)}
                                            onPromote={() => void promote(item)}
                                            onRemove={() => void remove(item)}
                                        />
                                    ))}
                                </ul>
                            )}
                            {busyId ? <Loader2 size={14} className="mx-auto mt-2 animate-spin text-muted-foreground" /> : null}
                        </div>
                        {selectedItems.length > 0 ? (
                            <div className="flex shrink-0 items-center gap-3 border-t border-border/60 px-6 py-3">
                                <span className="text-xs tabular-nums text-muted-foreground">
                                    {t('references.scratch.selectedCount', { count: selectedItems.length })}
                                </span>
                                <button type="button" className={cn(ACTION_CLASS, 'text-muted-foreground')} onClick={() => setSelectedIds([])}>
                                    {t('references.scratch.clearSelection')}
                                </button>
                                <Button size="sm" className="ml-auto" onClick={insertSelected}>
                                    <CornerDownLeft size={12} />
                                    {t('references.scratch.insertSelected', { count: selectedItems.length })}
                                </Button>
                            </div>
                        ) : null}
                    </div>
                </DialogContent>
            </Dialog>
        </>
    );
}
