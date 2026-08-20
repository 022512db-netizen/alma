import { useCallback, useEffect, useRef, useState } from 'react';
import useSWR from 'swr';
import { Loader2 } from 'lucide-react';
import { toast } from 'sonner';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { referencesApiClient } from '@/services';
import { REFERENCE_KIND_META, parsePickerQuery, type ReferenceCandidate } from '@/lib/references/core';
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
    const inputRef = useRef<HTMLInputElement>(null);
    const debounced = useDebounced(query, 150);
    const { kind, query: bareQuery } = parsePickerQuery(debounced);

    useEffect(() => {
        if (open) {
            setQuery('');
            setTimeout(() => inputRef.current?.focus(), 50);
        }
    }, [open]);

    const { data, isLoading } = useSWR<ReferenceCandidate[]>(
        open ? ['reference-link-search', bareQuery, kind, threadId ?? ''] : null,
        () => referencesApiClient.search({ query: bareQuery, kinds: kind ? [kind] : undefined, threadId, limitPerKind: kind ? 30 : 5 }),
        { revalidateOnFocus: false, dedupingInterval: 1500, keepPreviousData: true }
    );
    const results = (data ?? []).filter(c => c.uri !== fromUri);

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
                        placeholder={t('references.link.searchPlaceholder')}
                        className="h-9"
                    />
                </div>
                <div className="max-h-[320px] overflow-y-auto px-2 pb-3">
                    {results.length === 0 ? (
                        <div className="py-6 text-center text-sm text-muted-foreground">
                            {isLoading ? t('references.picker.searching') : t('references.picker.empty')}
                        </div>
                    ) : (
                        results.map(c => (
                            <button
                                key={c.uri}
                                type="button"
                                disabled={busyUri !== null}
                                onClick={() => handlePick(c)}
                                className={cn(
                                    'flex w-full items-center gap-2 rounded-sm px-3 py-2 text-left text-sm transition-colors hover:bg-muted disabled:opacity-60',
                                    busyUri === c.uri && 'bg-muted'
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
