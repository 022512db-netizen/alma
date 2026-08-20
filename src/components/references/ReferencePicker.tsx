import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import useSWR from 'swr';
import { Popover, PopoverAnchor, PopoverContent } from '@/components/ui/popover';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { referencesApiClient } from '@/services';
import { REFERENCE_KIND_META, REFERENCE_KINDS, parsePickerQuery, type ReferenceCandidate, type ReferenceKind } from '@/lib/references/core';
import { ReferenceKindIcon } from './referenceKindIcon';

export interface ReferencePickerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    /** Raw text after the `@` trigger, e.g. `skill:brow`. */
    searchValue: string;
    onSelect: (candidate: ReferenceCandidate) => void;
    threadId?: string | null;
    workspaceId?: string | null;
}

const KIND_HINTS: ReferenceKind[] = ['file', 'project', 'host', 'agent', 'skill', 'prompt', 'thread', 'message', 'snippet'];

function useDebounced<T>(value: T, ms: number): T {
    const [v, setV] = useState(value);
    useEffect(() => {
        const t = setTimeout(() => setV(value), ms);
        return () => clearTimeout(t);
    }, [value, ms]);
    return v;
}

/**
 * The `@` picker: one list over every referenceable kind, grouped by kind,
 * searched server-side (`/api/refs/search`). `@kind:query` narrows to a kind.
 */
export function ReferencePicker({ open, onOpenChange, searchValue, onSelect, threadId, workspaceId }: ReferencePickerProps) {
    const { t } = useI18n();
    const [selectedIndex, setSelectedIndex] = useState(0);
    const listRef = useRef<HTMLDivElement>(null);

    const { kind: kindFilter, query } = useMemo(() => parsePickerQuery(searchValue), [searchValue]);
    const debouncedQuery = useDebounced(query, 120);

    const { data, isLoading } = useSWR<ReferenceCandidate[]>(
        open ? ['reference-picker', debouncedQuery, kindFilter, threadId ?? '', workspaceId ?? ''] : null,
        () =>
            referencesApiClient.search({
                query: debouncedQuery,
                kinds: kindFilter ? [kindFilter] : undefined,
                threadId,
                workspaceId,
                limitPerKind: kindFilter ? 40 : debouncedQuery ? 6 : 4,
            }),
        { revalidateOnFocus: false, dedupingInterval: 2000, keepPreviousData: true }
    );
    const items = useMemo(() => data ?? [], [data]);

    // Rows = kind headers + items, flattened for keyboard navigation over items only.
    const grouped = useMemo(() => {
        const groups = new Map<ReferenceKind, ReferenceCandidate[]>();
        for (const c of items) {
            const list = groups.get(c.kind) ?? [];
            list.push(c);
            groups.set(c.kind, list);
        }
        return Array.from(groups.entries()).sort((a, b) => REFERENCE_KIND_META[a[0]].order - REFERENCE_KIND_META[b[0]].order);
    }, [items]);
    const flat = useMemo(() => grouped.flatMap(([, list]) => list), [grouped]);

    useEffect(() => {
        if (open) setSelectedIndex(0);
    }, [open, flat.length, debouncedQuery, kindFilter]);

    useEffect(() => {
        if (!open || !listRef.current) return;
        listRef.current.querySelector(`[data-index="${selectedIndex}"]`)?.scrollIntoView({ block: 'nearest' });
    }, [open, selectedIndex]);

    const handleSelect = useCallback(
        (c: ReferenceCandidate) => {
            onSelect(c);
            onOpenChange(false);
        },
        [onSelect, onOpenChange]
    );

    useEffect(() => {
        if (!open) return;
        const handleKeyDown = (e: KeyboardEvent) => {
            // IME-safe: while a composition is in progress (typing pinyin →
            // Chinese), let Enter/arrows go to the input method. Otherwise the
            // capture-phase listener would steal the Enter that confirms the
            // candidate. Once composition ends, Enter selects the highlighted
            // reference (first option by default).
            if (e.isComposing || e.keyCode === 229) return;
            const n = flat.length;
            if (e.key === 'ArrowDown' || (e.ctrlKey && e.key === 'n') || (e.key === 'Tab' && !e.shiftKey)) {
                e.preventDefault();
                e.stopPropagation();
                if (n) setSelectedIndex(prev => (prev + 1) % n);
                return;
            }
            if (e.key === 'ArrowUp' || (e.ctrlKey && e.key === 'p') || (e.key === 'Tab' && e.shiftKey)) {
                e.preventDefault();
                e.stopPropagation();
                if (n) setSelectedIndex(prev => (prev - 1 + n) % n);
                return;
            }
            if (e.key === 'Enter') {
                if (!n) return;
                e.preventDefault();
                e.stopPropagation();
                const c = flat[selectedIndex];
                if (c) handleSelect(c);
                return;
            }
            if (e.key === 'Escape') {
                e.preventDefault();
                e.stopPropagation();
                onOpenChange(false);
            }
        };
        document.addEventListener('keydown', handleKeyDown, true);
        return () => document.removeEventListener('keydown', handleKeyDown, true);
    }, [open, flat, selectedIndex, handleSelect, onOpenChange]);

    const kindLabel = (k: ReferenceKind) => t(`references.kinds.${k}`, { defaultValue: REFERENCE_KIND_META[k].label });

    let runningIndex = -1;

    return (
        <Popover open={open} onOpenChange={onOpenChange}>
            <PopoverAnchor asChild>
                <span className="absolute bottom-full left-0" />
            </PopoverAnchor>
            <PopoverContent
                className="w-[380px] p-0"
                side="top"
                align="start"
                sideOffset={8}
                onOpenAutoFocus={e => e.preventDefault()}
                onCloseAutoFocus={e => e.preventDefault()}
            >
                <div className="overflow-hidden rounded-md border bg-popover text-popover-foreground">
                    <div className="flex items-center justify-between px-2 py-1.5 text-xs font-medium text-muted-foreground">
                        <span>{kindFilter ? kindLabel(kindFilter) : t('references.picker.title')}</span>
                        {isLoading && <span className="text-[10px] opacity-60">{t('references.picker.searching')}</span>}
                    </div>
                    <div ref={listRef} className="max-h-[300px] overflow-y-auto p-1">
                        {flat.length === 0 ? (
                            <div className="py-4 text-center text-sm text-muted-foreground">
                                {isLoading ? t('references.picker.searching') : t('references.picker.empty')}
                            </div>
                        ) : (
                            grouped.map(([kind, list]) => (
                                <div key={kind} className="mb-1 last:mb-0">
                                    {!kindFilter && (
                                        <div className="flex items-center gap-1.5 px-2 pb-0.5 pt-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground/70">
                                            <ReferenceKindIcon kind={kind} size={11} />
                                            {kindLabel(kind)}
                                        </div>
                                    )}
                                    {list.map(c => {
                                        runningIndex += 1;
                                        const index = runningIndex;
                                        return (
                                            <div
                                                key={c.uri}
                                                data-index={index}
                                                onClick={() => handleSelect(c)}
                                                onMouseEnter={() => setSelectedIndex(index)}
                                                className={cn(
                                                    'flex cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-none transition-colors',
                                                    index === selectedIndex ? 'bg-foreground/10 text-foreground' : 'hover:bg-foreground/5 hover:text-foreground'
                                                )}
                                            >
                                                <ReferenceKindIcon kind={c.kind} className="shrink-0 text-muted-foreground" />
                                                <div className="min-w-0 flex-1 text-left">
                                                    <div className="truncate font-medium">{c.title}</div>
                                                    {c.subtitle && <p className="mt-0.5 truncate text-xs text-muted-foreground">{c.subtitle}</p>}
                                                </div>
                                            </div>
                                        );
                                    })}
                                </div>
                            ))
                        )}
                    </div>
                    {!kindFilter && (
                        <div className="flex flex-wrap items-center gap-1 border-t px-2 py-1.5 text-[10px] text-muted-foreground/70">
                            <span className="mr-1">{t('references.picker.filterHint')}</span>
                            {KIND_HINTS.filter(k => REFERENCE_KINDS.includes(k)).map(k => (
                                <span key={k} className="rounded bg-muted px-1 font-mono">
                                    {REFERENCE_KIND_META[k].prefixes[0]}:
                                </span>
                            ))}
                        </div>
                    )}
                </div>
            </PopoverContent>
        </Popover>
    );
}
