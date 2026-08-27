import { useCallback, useEffect, useRef, useState } from 'react';
import useSWR from 'swr';
import { Loader2 } from 'lucide-react';
import { toast } from 'sonner';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { referencesApiClient } from '@/services';
import { REFERENCE_KIND_META, parsePickerQuery, parseReferenceUri, type ReferenceCandidate } from '@/lib/references/core';
import { ReferenceKindIcon } from './referenceKindIcon';

interface ReferenceLinkDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    /** The object the new relation starts from. */
    fromUri: string;
    fromTitle: string;
    onLinked?: (toUri: string) => void;
    threadId?: string | null;
}

function useDebounced<T>(value: T, ms: number): T {
    const [v, setV] = useState(value);
    useEffect(() => {
        const t = setTimeout(() => setV(value), ms);
        return () => clearTimeout(t);
    }, [value, ms]);
    return v;
}

/**
 * Pick a target object and assert a manual object↔object relation from
 * `fromUri`. Used from a reference chip's "关联" action.
 */
export function ReferenceLinkDialog({ open, onOpenChange, fromUri, fromTitle, onLinked, threadId }: ReferenceLinkDialogProps) {
    const { t } = useI18n();
    const [query, setQuery] = useState('');
    const [busyUri, setBusyUri] = useState<string | null>(null);
    const [activeIndex, setActiveIndex] = useState(0);
    const inputRef = useRef<HTMLInputElement>(null);
    const listRef = useRef<HTMLDivElement>(null);
    const debounced = useDebounced(query, 150);
    const { kind, query: bareQuery } = parsePickerQuery(debounced);

    // A file's linking dialog may open outside any thread context (file tree,
    // chip in a non-thread view) — without a workspace the file provider
    // returns NOTHING, so same-project files were unsearchable from one
    // direction while findable from the other (user report). The source URI
    // itself carries the workspace for file objects: alma://file/<ws>/<path>.
    const fromRef = parseReferenceUri(fromUri);
    const workspaceId = fromRef?.kind === 'file' ? (fromRef.id.split('/')[0] ?? null) : null;

    useEffect(() => {
        if (open) {
            setQuery('');
            setActiveIndex(0);
            setTimeout(() => inputRef.current?.focus(), 50);
        }
    }, [open]);

    const { data, isLoading } = useSWR<ReferenceCandidate[]>(
        open ? ['reference-link-search', bareQuery, kind, threadId ?? '', workspaceId ?? ''] : null,
        () => referencesApiClient.search({ query: bareQuery, kinds: kind ? [kind] : undefined, threadId, workspaceId, limitPerKind: kind ? 30 : 5 }),
        { revalidateOnFocus: false, dedupingInterval: 1500, keepPreviousData: true }
    );
    const results = (data ?? []).filter(c => c.uri !== fromUri);

    // Keep the keyboard cursor inside the (changing) result list.
    useEffect(() => {
        setActiveIndex(prev => Math.min(prev, Math.max(0, results.length - 1)));
    }, [results.length]);

    // Keep the active row visible while arrowing through a scrolling list.
    useEffect(() => {
        listRef.current?.querySelector(`[data-index="${activeIndex}"]`)?.scrollIntoView({ block: 'nearest' });
    }, [activeIndex]);

    const handlePick = useCallback(
        async (candidate: ReferenceCandidate) => {
            setBusyUri(candidate.uri);
            try {
                await referencesApiClient.link(fromUri, candidate.uri, candidate.title);
                toast.success(t('references.link.linked', { title: candidate.title }));
                onLinked?.(candidate.uri);
                onOpenChange(false);
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
            } finally {
                setBusyUri(null);
            }
        },
        [fromUri, onLinked, onOpenChange, t]
    );

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-[480px] gap-0 p-0">
                <DialogHeader className="px-6 pb-2 pt-6">
                    <DialogTitle className="text-sm font-medium">{t('references.link.title', { title: fromTitle })}</DialogTitle>
                </DialogHeader>
                <div className="px-6 pb-2">
                    <Input
                        ref={inputRef}
                        value={query}
                        onChange={e => setQuery(e.target.value)}
                        onKeyDown={e => {
                            // IME composition owns Enter/arrows (same rule as the
                            // composer's @ picker — see the isComposing lesson there).
                            if (e.nativeEvent.isComposing) return;
                            if (e.key === 'ArrowDown') {
                                e.preventDefault();
                                setActiveIndex(i => Math.min(i + 1, results.length - 1));
                            } else if (e.key === 'ArrowUp') {
                                e.preventDefault();
                                setActiveIndex(i => Math.max(i - 1, 0));
                            } else if (e.key === 'Enter' && results[activeIndex] && busyUri === null) {
                                e.preventDefault();
                                void handlePick(results[activeIndex]);
                            }
                        }}
                        placeholder={t('references.link.searchPlaceholder')}
                        className="h-9"
                    />
                </div>
                <div ref={listRef} className="max-h-[320px] overflow-y-auto px-2 pb-3">
                    {results.length === 0 ? (
                        <div className="py-6 text-center text-sm text-muted-foreground">
                            {isLoading ? t('references.picker.searching') : t('references.picker.empty')}
                        </div>
                    ) : (
                        results.map((c, index) => (
                            <button
                                key={c.uri}
                                type="button"
                                data-index={index}
                                disabled={busyUri !== null}
                                onClick={() => handlePick(c)}
                                onMouseMove={() => setActiveIndex(index)}
                                className={cn(
                                    'flex w-full items-center gap-2 rounded-sm px-3 py-2 text-left text-sm transition-colors disabled:opacity-60',
                                    (busyUri === c.uri || (busyUri === null && index === activeIndex)) && 'bg-muted'
                                )}
                            >
                                <ReferenceKindIcon kind={c.kind} className="shrink-0 text-muted-foreground" />
                                <span className="min-w-0 flex-1">
                                    <span className="block truncate font-medium">{c.title}</span>
                                    {c.subtitle && <span className="block truncate text-xs text-muted-foreground">{c.subtitle}</span>}
                                </span>
                                <span className="shrink-0 text-[10px] uppercase tracking-wide text-muted-foreground/70">
                                    {busyUri === c.uri ? (
                                        <Loader2 size={12} className="animate-spin" />
                                    ) : (
                                        t(`references.kinds.${c.kind}`, { defaultValue: REFERENCE_KIND_META[c.kind].label })
                                    )}
                                </span>
                            </button>
                        ))
                    )}
                </div>
            </DialogContent>
        </Dialog>
    );
}
