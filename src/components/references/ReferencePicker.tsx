import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from 'react';
import useSWR, { useSWRConfig } from 'swr';
import { AlertCircle, ChevronLeft, Star, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { Popover, PopoverAnchor, PopoverContent } from '@/components/ui/popover';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { referencesApiClient, type ReferenceKindInfo } from '@/services';
import { REFERENCE_KIND_META, normalizeKindAlias, splitPickerPrefix, type ReferenceCandidate, type ReferenceKind } from '@/lib/references/core';
import { ReferenceKindIcon } from './referenceKindIcon';

export interface ReferencePickerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    /** Raw text after the `@` trigger, e.g. `skill:brow`. */
    searchValue: string;
    onSelect: (candidate: ReferenceCandidate) => void;
    /** Autocomplete a kind filter: rewrites the composer's `@…` run to `@<prefix>:`. */
    onKindPick: (prefix: string) => void;
    /** Leave a kind drill-down and return to the mixed list. */
    onKindClear?: () => void;
    threadId?: string | null;
    workspaceId?: string | null;
    /**
     * The field that drives the picker when it lives outside the popover.
     * A picker opened from that field's focus would otherwise see the same
     * focusin as a focus outside and dismiss itself at once (a visible flash).
     */
    inputRef?: RefObject<HTMLElement | null>;
}

function useDebounced<T>(value: T, ms: number): T {
    const [v, setV] = useState(value);
    useEffect(() => {
        const t = setTimeout(() => setV(value), ms);
        return () => clearTimeout(t);
    }, [value, ms]);
    return v;
}

interface Analysis {
    kindFilter: ReferenceKind | null;
    query: string;
    /** Kinds whose name/prefix matches what the user is typing (before a colon). */
    typeMatches: ReferenceKindInfo[];
    /** A `<prefix>:` the user typed that is not a valid kind. */
    invalidPrefix: string | null;
}

function analyze(raw: string, kinds: ReferenceKindInfo[], labelOf: (kind: ReferenceKind) => string): Analysis {
    const available = kinds.filter(k => k.available);
    // Every spelling of a kind a person may type before the colon: its id,
    // the registry aliases (English + 中文 + 日本語) and the label the picker
    // itself shows in the UI language — if the list says 「片段」, `@片段:`
    // has to land there.
    const names = (k: ReferenceKindInfo) =>
        [k.kind, k.label, labelOf(k.kind), ...k.prefixes, ...(REFERENCE_KIND_META[k.kind]?.prefixes ?? [])].map(normalizeKindAlias).filter(Boolean);
    const byPrefix = new Map<string, ReferenceKindInfo>();
    for (const k of available) {
        for (const n of names(k)) if (!byPrefix.has(n)) byPrefix.set(n, k);
    }
    const colon = splitPickerPrefix(raw);
    if (colon) {
        const prefix = normalizeKindAlias(colon.prefix);
        const hit = byPrefix.get(prefix);
        if (hit) return { kindFilter: hit.kind, query: colon.rest, typeMatches: [], invalidPrefix: null };
        // A spaced, unknown head is prose with a colon in it, not a mistyped kind.
        if (/\s/.test(colon.prefix)) return { kindFilter: null, query: raw, typeMatches: [], invalidPrefix: null };
        // Unknown type before the colon → suggest close matches, don't silently
        // fall back to a generic search (which reads as "I'm in that type").
        // Bidirectional: "mcp_tool" should recover "mcp" (prefix.startsWith(kindPrefix)),
        // and "mc" should still suggest "mcp" (kindPrefix.startsWith(prefix)).
        const matches = available.filter(k => names(k).some(x => x.startsWith(prefix) || prefix.startsWith(x)));
        return { kindFilter: null, query: '', typeMatches: matches, invalidPrefix: colon.prefix };
    }
    const typed = normalizeKindAlias(raw.trim());
    const typeMatches = typed ? available.filter(k => names(k).some(x => x.startsWith(typed))) : [];
    return { kindFilter: null, query: raw, typeMatches, invalidPrefix: null };
}

type Row = { type: 'kind'; info: ReferenceKindInfo } | { type: 'obj'; cand: ReferenceCandidate };

/**
 * The `@` picker: one list over every referenceable kind, searched server-side
 * (`/api/refs/search`). Typing a kind name first surfaces the matching TYPES
 * (selecting one autocompletes `@kind:` and narrows the scope); `@kind:query`
 * filters to that kind. Each kind shows its search scope (this thread / project
 * / global).
 */
export function ReferencePicker({ open, onOpenChange, searchValue, onSelect, onKindPick, onKindClear, threadId, workspaceId, inputRef }: ReferencePickerProps) {
    const { t } = useI18n();
    const [selectedIndex, setSelectedIndex] = useState(0);
    const [favoritesOnly, setFavoritesOnly] = useState(false);
    const listRef = useRef<HTMLDivElement>(null);

    const { data: kinds } = useSWR<ReferenceKindInfo[]>('reference-kinds', () => referencesApiClient.getKinds(), {
        revalidateOnFocus: false,
        dedupingInterval: 60000,
    });
    const kindList = useMemo(() => kinds ?? [], [kinds]);
    const kindLabel = useCallback((k: ReferenceKind) => t(`references.kinds.${k}`, { defaultValue: REFERENCE_KIND_META[k].label }), [t]);
    const { kindFilter, query, typeMatches, invalidPrefix } = useMemo(() => analyze(searchValue, kindList, kindLabel), [searchValue, kindList, kindLabel]);
    const favoritesFilterActive = favoritesOnly && (!kindFilter || kindFilter === 'thread');
    const visibleTypeMatches = useMemo(() => (favoritesFilterActive ? [] : typeMatches), [favoritesFilterActive, typeMatches]);
    const debouncedQuery = useDebounced(query, 120);
    // Browse mode shows a few per kind; a full group means "probably truncated"
    // and gets a "view all" row (fixes: only part of the configured Agents
    // were visible with no way to see the rest).
    const perKindCap = kindFilter ? 40 : debouncedQuery ? 6 : 4;

    // Don't run an object search while showing a "no such type" state.
    const runObjectSearch = open && invalidPrefix === null;
    const { data, isLoading } = useSWR<ReferenceCandidate[]>(
        runObjectSearch ? ['reference-picker', debouncedQuery, kindFilter, favoritesFilterActive, threadId ?? '', workspaceId ?? ''] : null,
        () =>
            referencesApiClient.search({
                query: debouncedQuery,
                kinds: kindFilter ? [kindFilter] : undefined,
                threadId,
                workspaceId,
                limitPerKind: perKindCap,
                favoritesOnly: favoritesFilterActive,
            }),
        { revalidateOnFocus: false, dedupingInterval: 2000, keepPreviousData: true }
    );
    const items = useMemo(() => data ?? [], [data]);

    const grouped = useMemo(() => {
        const groups = new Map<ReferenceKind, ReferenceCandidate[]>();
        for (const c of items) {
            const list = groups.get(c.kind) ?? [];
            list.push(c);
            groups.set(c.kind, list);
        }
        // When searching cross-kind, results are already relevance-sorted; keep
        // that order (highest score first) instead of re-grouping by kind, so
        // the exact match sits at the top. Only group in browse / kind-filter.
        return Array.from(groups.entries()).sort((a, b) => REFERENCE_KIND_META[a[0]].order - REFERENCE_KIND_META[b[0]].order);
    }, [items]);
    const showGrouped = !debouncedQuery || Boolean(kindFilter);

    // Flat navigable rows: kind suggestions first, then object results.
    const flat: Row[] = useMemo(() => {
        const rows: Row[] = visibleTypeMatches.map(info => ({ type: 'kind', info }));
        if (showGrouped) rows.push(...grouped.flatMap(([, list]) => list.map(cand => ({ type: 'obj', cand }) as Row)));
        else rows.push(...items.map(cand => ({ type: 'obj', cand }) as Row));
        return rows;
    }, [visibleTypeMatches, showGrouped, grouped, items]);

    useEffect(() => {
        if (open) setSelectedIndex(0);
    }, [open, flat.length, debouncedQuery, kindFilter]);

    useEffect(() => {
        if (!open) setFavoritesOnly(false);
    }, [open]);

    useEffect(() => {
        if (kindFilter && kindFilter !== 'thread') setFavoritesOnly(false);
    }, [kindFilter]);

    useEffect(() => {
        if (!open || !listRef.current) return;
        listRef.current.querySelector(`[data-index="${selectedIndex}"]`)?.scrollIntoView({ block: 'nearest' });
    }, [open, selectedIndex]);

    const scopeLabel = useCallback((s: 'thread' | 'project' | 'global') => t(`references.scope.${s}`), [t]);

    const activate = useCallback(
        (row: Row) => {
            if (row.type === 'kind') {
                onKindPick(row.info.prefixes[0]);
            } else {
                onSelect(row.cand);
                onOpenChange(false);
            }
        },
        [onKindPick, onSelect, onOpenChange]
    );

    // Snippets are the one kind a person makes by hand — and by mis-tap: the
    // scratch tray's 「升级为 @」 sits where a quick click lands, so useless
    // snippets pile up. Let the list that shows them also remove them.
    const { mutate } = useSWRConfig();
    const deleteSnippet = useCallback(
        async (cand: ReferenceCandidate) => {
            try {
                await referencesApiClient.deleteSnippet(cand.id);
                void mutate(
                    key => Array.isArray(key) && (key[0] === 'reference-picker' || (key[0] === 'reference-resolve' && key[1] === cand.uri)),
                    undefined,
                    {
                        revalidate: true,
                    }
                );
                toast.success(t('references.deleteSnippet.deleted'), { description: cand.title });
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
            }
        },
        [mutate, t]
    );

    useEffect(() => {
        if (!open) return;
        const handleKeyDown = (e: KeyboardEvent) => {
            // IME-safe: don't hijack the Enter/arrows that drive a composition.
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
                const row = flat[selectedIndex];
                if (row) activate(row);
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
    }, [open, flat, selectedIndex, activate, onOpenChange]);

    let idx = -1;
    const activeKind = kindFilter ? kindList.find(k => k.kind === kindFilter) : null;

    return (
        <Popover open={open} onOpenChange={onOpenChange}>
            <PopoverAnchor asChild>
                <span className="absolute bottom-full left-0" />
            </PopoverAnchor>
            <PopoverContent
                className="w-[400px] p-0"
                side="top"
                align="start"
                sideOffset={8}
                onOpenAutoFocus={e => e.preventDefault()}
                onCloseAutoFocus={e => e.preventDefault()}
                onInteractOutside={e => {
                    const input = inputRef?.current;
                    if (input && e.target instanceof Node && input.contains(e.target)) e.preventDefault();
                }}
            >
                <div className="overflow-hidden rounded-md border bg-popover text-popover-foreground">
                    <div className="flex items-center justify-between px-2 py-1.5 text-xs font-medium text-muted-foreground">
                        {/* Drilling into a kind rewrites the composer text to
                            `@kind:`, so the way back is to drop that prefix.
                            Without this the only exits were picking something or
                            Escape — i.e. abandoning the whole picker just to look
                            at a different kind. */}
                        {activeKind && onKindClear ? (
                            <button
                                type="button"
                                onClick={onKindClear}
                                className="-ml-1 flex items-center gap-1.5 rounded-sm px-1 py-0.5 transition-colors hover:bg-foreground/5 hover:text-foreground"
                                title={t('references.picker.back')}
                            >
                                <ChevronLeft size={12} className="shrink-0" />
                                <ReferenceKindIcon kind={activeKind.kind} size={12} />
                                {kindLabel(activeKind.kind)}
                            </button>
                        ) : (
                            <span className="flex items-center gap-1.5">
                                {activeKind ? (
                                    <>
                                        <ReferenceKindIcon kind={activeKind.kind} size={12} />
                                        {kindLabel(activeKind.kind)}
                                    </>
                                ) : (
                                    t('references.picker.title')
                                )}
                            </span>
                        )}
                        <span className="flex items-center gap-1.5">
                            {(!activeKind || activeKind.kind === 'thread') && (
                                <button
                                    type="button"
                                    aria-pressed={favoritesFilterActive}
                                    onClick={() => setFavoritesOnly(value => !value)}
                                    className={cn(
                                        'flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] font-normal normal-case transition-colors',
                                        favoritesFilterActive ? 'bg-amber-500/15 text-amber-600 dark:text-amber-400' : 'bg-muted hover:text-foreground'
                                    )}
                                >
                                    <Star size={10} className={favoritesFilterActive ? 'fill-current' : undefined} />
                                    {t('references.picker.favorites')}
                                </button>
                            )}
                            {activeKind ? (
                                <span className="rounded bg-muted px-1 text-[10px] font-normal normal-case">{scopeLabel(activeKind.scope)}</span>
                            ) : isLoading ? (
                                <span className="text-[10px] opacity-60">{t('references.picker.searching')}</span>
                            ) : null}
                        </span>
                    </div>

                    {invalidPrefix && (
                        <div className="mx-1 mb-1 flex items-center gap-1.5 rounded-sm bg-destructive/10 px-2 py-1.5 text-xs text-destructive">
                            <AlertCircle size={12} className="shrink-0" />
                            <span>{t('references.picker.unknownType', { name: invalidPrefix })}</span>
                        </div>
                    )}

                    <div ref={listRef} className="max-h-[320px] overflow-y-auto p-1">
                        {visibleTypeMatches.length > 0 && (
                            <div className="mb-1">
                                <div className="px-2 pb-0.5 pt-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground/70">
                                    {t('references.picker.types')}
                                </div>
                                {visibleTypeMatches.map(info => {
                                    idx += 1;
                                    const i = idx;
                                    return (
                                        <div
                                            key={`kind-${info.kind}`}
                                            data-index={i}
                                            onClick={() => onKindPick(info.prefixes[0])}
                                            onMouseEnter={() => setSelectedIndex(i)}
                                            className={cn(
                                                'flex cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-none transition-colors',
                                                i === selectedIndex ? 'bg-foreground/10 text-foreground' : 'hover:bg-foreground/5 hover:text-foreground'
                                            )}
                                        >
                                            <ReferenceKindIcon kind={info.kind} className="shrink-0 text-muted-foreground" />
                                            <span className="flex-1 text-left font-medium">{kindLabel(info.kind)}</span>
                                            <span className="shrink-0 font-mono text-[10px] text-muted-foreground">{info.prefixes[0]}:</span>
                                            <span className="shrink-0 rounded bg-muted px-1 text-[10px] text-muted-foreground">{scopeLabel(info.scope)}</span>
                                        </div>
                                    );
                                })}
                            </div>
                        )}

                        {!invalidPrefix && showGrouped
                            ? grouped.map(([kind, list]) => (
                                  <div key={kind} className="mb-1 last:mb-0">
                                      {!kindFilter && (
                                          <div className="flex items-center gap-1.5 px-2 pb-0.5 pt-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground/70">
                                              <ReferenceKindIcon kind={kind} size={11} />
                                              {kindLabel(kind)}
                                              <span className="ml-auto rounded bg-muted px-1 font-normal normal-case tracking-normal">
                                                  {scopeLabel(REFERENCE_KIND_META[kind].scope)}
                                              </span>
                                          </div>
                                      )}
                                      {list.map(c => {
                                          idx += 1;
                                          const i = idx;
                                          return (
                                              <ObjectRow
                                                  key={c.uri}
                                                  c={c}
                                                  index={i}
                                                  selected={i === selectedIndex}
                                                  onHover={() => setSelectedIndex(i)}
                                                  onClick={() => activate({ type: 'obj', cand: c })}
                                                  onDelete={c.kind === 'snippet' ? () => void deleteSnippet(c) : undefined}
                                                  deleteLabel={t('references.deleteSnippet.action')}
                                              />
                                          );
                                      })}
                                      {!kindFilter && list.length >= perKindCap && (
                                          <button
                                              type="button"
                                              onClick={() => onKindPick(REFERENCE_KIND_META[kind].prefixes[0])}
                                              className="flex w-full cursor-pointer items-center gap-1.5 rounded-sm px-2 py-1 text-left text-[11px] text-muted-foreground transition-colors hover:bg-foreground/5 hover:text-foreground"
                                          >
                                              {t('references.picker.viewAll', { kind: kindLabel(kind) })}
                                          </button>
                                      )}
                                  </div>
                              ))
                            : !invalidPrefix &&
                              items.map(c => {
                                  idx += 1;
                                  const i = idx;
                                  return (
                                      <ObjectRow
                                          key={c.uri}
                                          c={c}
                                          index={i}
                                          selected={i === selectedIndex}
                                          onHover={() => setSelectedIndex(i)}
                                          onClick={() => activate({ type: 'obj', cand: c })}
                                          onDelete={c.kind === 'snippet' ? () => void deleteSnippet(c) : undefined}
                                          deleteLabel={t('references.deleteSnippet.action')}
                                          showKind
                                      />
                                  );
                              })}

                        {flat.length === 0 && (
                            <div className="py-4 text-center text-sm text-muted-foreground">
                                {isLoading ? t('references.picker.searching') : invalidPrefix ? t('references.picker.pickType') : t('references.picker.empty')}
                            </div>
                        )}
                    </div>

                    {!kindFilter && !invalidPrefix && (
                        <div className="border-t px-2 py-1.5 text-[10px] text-muted-foreground/70">{t('references.picker.filterHint')}</div>
                    )}
                </div>
            </PopoverContent>
        </Popover>
    );
}

function ObjectRow({
    c,
    index,
    selected,
    onHover,
    onClick,
    onDelete,
    deleteLabel,
    showKind,
}: {
    c: ReferenceCandidate;
    index: number;
    selected: boolean;
    onHover: () => void;
    onClick: () => void;
    /** Present only for objects the row may remove (snippets); shown on hover / selection. */
    onDelete?: () => void;
    deleteLabel?: string;
    showKind?: boolean;
}) {
    return (
        <div
            data-index={index}
            onClick={onClick}
            onMouseEnter={onHover}
            className={cn(
                'group flex cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-none transition-colors',
                selected ? 'bg-foreground/10 text-foreground' : 'hover:bg-foreground/5 hover:text-foreground'
            )}
        >
            <ReferenceKindIcon kind={c.kind} className="shrink-0 text-muted-foreground" />
            <div className="min-w-0 flex-1 text-left">
                <div className="truncate font-medium">{c.title}</div>
                {c.subtitle && <p className="mt-0.5 truncate text-xs text-muted-foreground">{c.subtitle}</p>}
            </div>
            {showKind && <span className="shrink-0 text-[10px] uppercase tracking-wide text-muted-foreground/60">{REFERENCE_KIND_META[c.kind].label}</span>}
            {onDelete && (
                <button
                    type="button"
                    aria-label={deleteLabel}
                    title={deleteLabel}
                    onClick={e => {
                        e.preventDefault();
                        e.stopPropagation();
                        onDelete();
                    }}
                    className={cn(
                        'shrink-0 rounded p-0.5 text-muted-foreground/60 transition-opacity hover:text-destructive',
                        selected ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'
                    )}
                >
                    <Trash2 className="size-3.5" />
                </button>
            )}
        </div>
    );
}
