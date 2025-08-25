/* eslint-disable @typescript-eslint/no-explicit-any */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Search, Loader2, MessageSquare } from 'lucide-react';
import { ChatMessage, ChatThread } from '@/services';
import { chatApiClient } from '@/services';
import { combinedFuzzyScore } from '@/lib/fuzzy';
import { cn } from '@/lib/utils';
import { useNavigate } from 'react-router-dom';

interface ThreadIndexItem {
    id: string;
    title: string;
    updatedAt: string;
    contentText?: string; // concatenated text from messages
    messages?: ChatMessage[];
    indexed?: boolean; // whether we've attempted indexing this thread's messages
}

interface ThreadSearchModalProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    threads: ChatThread[];
}

export function ThreadSearchModal({ open, onOpenChange, threads }: ThreadSearchModalProps) {
    const navigate = useNavigate();
    const [query, setQuery] = useState('');
    const [visible, setVisible] = useState(false); // mount animation
    const [loadingIds, setLoadingIds] = useState<Set<string>>(new Set());
    const [indexMap, setIndexMap] = useState<Map<string, ThreadIndexItem>>(new Map());
    const [selected, setSelected] = useState(0);
    const inputRef = useRef<HTMLInputElement>(null);
    const indexMapRef = useRef(indexMap);
    const inFlightRef = useRef<Set<string>>(new Set());

    useEffect(() => {
        indexMapRef.current = indexMap;
    }, [indexMap]);

    // Build base index items from incoming threads
    useEffect(() => {
        if (!open) return;
        const next = new Map<string, ThreadIndexItem>();
        threads.forEach(t => {
            const existing = indexMapRef.current.get(t.id);
            next.set(t.id, {
                id: t.id,
                title: t.title,
                updatedAt: t.updatedAt,
                contentText: existing?.contentText,
                messages: existing?.messages,
                indexed: existing?.indexed,
            });
        });
        setIndexMap(next);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open, threads]);

    // Handle mount/unmount animation and focus
    useEffect(() => {
        if (open) {
            setVisible(true);
            const t = setTimeout(() => inputRef.current?.focus(), 50);
            return () => clearTimeout(t);
        } else {
            setVisible(false);
            setQuery('');
            setSelected(0);
        }
    }, [open]);

    // Derive results with fuzzy scoring
    const results = useMemo(() => {
        const arr = Array.from(indexMap.values());
        if (!query.trim()) return arr.slice(0, 50);
        return arr
            .map(item => ({
                item,
                score: combinedFuzzyScore({ title: item.title, content: item.contentText || '', updatedAt: item.updatedAt }, query),
            }))
            .filter(x => x.score > 0)
            .sort((a, b) => b.score - a.score)
            .map(x => x.item)
            .slice(0, 50);
    }, [indexMap, query]);

    // Keep selected index within bounds when results change
    useEffect(() => {
        if (selected >= results.length) setSelected(Math.max(0, results.length - 1));
    }, [results.length, selected]);

    // Keyboard navigation
    useEffect(() => {
        if (!open) return;
        const handler = (e: KeyboardEvent) => {
            if (e.key === 'Escape') {
                e.preventDefault();
                e.stopPropagation();
                onOpenChange(false);
                return;
            }
            // ctrl+n / ctrl+p for navigation
            if (e.ctrlKey && (e.key === 'n' || e.key === 'N')) {
                e.preventDefault();
                e.stopPropagation();
                setSelected(prev => Math.min(prev + 1, results.length - 1));
            } else if (e.ctrlKey && (e.key === 'p' || e.key === 'P')) {
                e.preventDefault();
                e.stopPropagation();
                setSelected(prev => Math.max(prev - 1, 0));
            } else if (e.key === 'ArrowDown') {
                e.preventDefault();
                e.stopPropagation();
                setSelected(prev => Math.min(prev + 1, results.length - 1));
            } else if (e.key === 'ArrowUp') {
                e.preventDefault();
                e.stopPropagation();
                setSelected(prev => Math.max(prev - 1, 0));
            } else if (e.key === 'Enter' || (e.ctrlKey && (e.key === 'm' || e.key === 'M'))) {
                e.preventDefault();
                e.stopPropagation();
                const target = results[selected];
                if (target) {
                    onOpenChange(false);
                    navigate(`/chat/${target.id}`);
                }
            }
        };
        document.addEventListener('keydown', handler);
        return () => document.removeEventListener('keydown', handler);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open, results, selected]);

    // Progressive background loading of message content to enrich contentText
    useEffect(() => {
        if (!open) return;
        let aborted = false;
        const concurrency = 3;

        const inFlight = inFlightRef.current;

        const pickNext = (): ThreadIndexItem | undefined => {
            const values = Array.from(indexMapRef.current.values());
            // Prefer recently updated threads first
            values.sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime());
            return values.find(v => !v.indexed && !inFlight.has(v.id));
        };

        const pump = () => {
            if (aborted) return;
            while (inFlight.size < concurrency) {
                const next = pickNext();
                if (!next) break;
                inFlight.add(next.id);
                setLoadingIds(prev => {
                    const n = new Set(prev);
                    n.add(next.id);
                    return n;
                });
                (async () => {
                    try {
                        const msgs = await chatApiClient.getMessages(next.id);
                        if (aborted) return;
                        const text = extractText(msgs).slice(0, 20_000);
                        setIndexMap(prev => {
                            const n = new Map(prev);
                            const current = n.get(next.id);
                            if (current) n.set(next.id, { ...current, contentText: text, messages: msgs, indexed: true });
                            return n;
                        });
                    } catch {
                        // ignore
                    } finally {
                        inFlight.delete(next.id);
                        setLoadingIds(prev => {
                            const n = new Set(prev);
                            n.delete(next.id);
                            return n;
                        });
                        if (!aborted) setTimeout(pump, 0);
                    }
                })();
            }
        };

        pump();

        return () => {
            aborted = true;
            inFlight.clear();
            setLoadingIds(new Set());
        };
    }, [open]);

    const handleRowClick = useCallback(
        (id: string) => {
            onOpenChange(false);
            navigate(`/chat/${id}`);
        },
        [navigate, onOpenChange]
    );

    const selectedItem = results[selected];
    const allMessages = useMemo(() => selectedItem && indexMap.get(selectedItem.id)?.messages, [indexMap, selectedItem]);
    const tokens = useMemo(() => tokenizeQuery(query), [query]);
    const matchedIndex = useMemo(() => findFirstMatchMessageIndex(allMessages || [], tokens), [allMessages, tokens]);
    const previewMessages = useMemo(() => {
        const msgs = allMessages || [];
        if (msgs.length === 0) return [] as ChatMessage[];
        if (matchedIndex == null) return msgs.slice(-8);
        const start = Math.max(0, matchedIndex - 3);
        const end = Math.min(msgs.length, matchedIndex + 5);
        return msgs.slice(start, end);
    }, [allMessages, matchedIndex]);
    const previewContainerRef = useRef<HTMLDivElement>(null);

    // Auto-scroll preview viewport to first highlight (without scrolling the modal)
    useEffect(() => {
        if (!open) return;
        const wrap = previewContainerRef.current;
        if (!wrap) return;
        const root = wrap.closest('[data-slot="scroll-area"]');
        const viewport = root?.querySelector('[data-slot="scroll-area-viewport"]') as HTMLElement | null;
        if (!viewport) return;
        const id = requestAnimationFrame(() => {
            const first = wrap.querySelector('.search-highlight') as HTMLElement | null;
            if (!first) return;
            const vpRect = viewport.getBoundingClientRect();
            const elRect = first.getBoundingClientRect();
            const deltaTop = elRect.top - vpRect.top;
            const target = viewport.scrollTop + deltaTop - (vpRect.height / 2 - elRect.height / 2);
            viewport.scrollTo({ top: Math.max(0, target), behavior: 'smooth' });
        });
        return () => cancelAnimationFrame(id);
    }, [open, selectedItem?.id, query, previewMessages.length]);

    if (!open) return null;

    return (
        <div className={cn('fixed inset-0 z-[200] flex items-center justify-center', 'transition-opacity duration-200', visible ? 'opacity-100' : 'opacity-0')}>
            {/* Backdrop */}
            <div className="absolute inset-0 bg-black/40 backdrop-blur-[2px]" onClick={() => onOpenChange(false)} />

            {/* Modal content */}
            <div
                className={cn(
                    'relative z-10 w-[900px] max-w-[92vw] h-[560px] max-h-[86vh] rounded-2xl overflow-hidden',
                    'border border-white/20 shadow-2xl',
                    'bg-white/70 dark:bg-neutral-900/70 backdrop-blur-xl',
                    'transition-transform duration-200',
                    visible ? 'scale-100 translate-y-0' : 'scale-95 translate-y-1'
                )}
                role="dialog"
                aria-modal="true"
            >
                {/* Header with search input */}
                <div className="p-4 border-b border-black/5 dark:border-white/10 bg-gradient-to-b from-white/50 to-transparent dark:from-white/[0.06]">
                    <div className="flex items-center gap-2">
                        <div className="flex items-center gap-2 flex-1 bg-white/60 dark:bg-white/5 rounded-lg px-3 py-2 border border-black/5 dark:border-white/10">
                            <Search size={16} className="opacity-70 shrink-0" />
                            <Input
                                ref={inputRef}
                                placeholder="Search threads..."
                                value={query}
                                onChange={e => {
                                    setQuery(e.target.value);
                                    setSelected(0);
                                }}
                                className="h-8 bg-transparent border-0 focus-visible:ring-0 focus-visible:outline-none shadow-none px-0"
                            />
                        </div>
                        <Button variant="ghost" size="sm" onClick={() => onOpenChange(false)} className="opacity-70 hover:opacity-100">
                            Close
                        </Button>
                    </div>
                </div>

                {/* Body: results list + preview */}
                <div className="h-[calc(100%-56px)] grid grid-cols-[360px_1fr] min-h-0">
                    {/* Results list */}
                    <div className="border-r border-black/5 dark:border-white/10 bg-white/40 dark:bg-white/[0.03] min-h-0 overflow-hidden">
                        <ScrollArea className="h-full">
                            <div className="py-2">
                                {results.length === 0 && <div className="px-4 py-10 text-sm text-muted-foreground">No results</div>}
                                {results.map((r, i) => (
                                    <button
                                        key={r.id}
                                        onClick={() => handleRowClick(r.id)}
                                        onMouseEnter={() => setSelected(i)}
                                        className={cn(
                                            'w-full text-left px-4 py-3 flex gap-3 items-start transition-colors',
                                            i === selected ? 'bg-primary/10 dark:bg-primary/15' : 'hover:bg-black/5 dark:hover:bg-white/10'
                                        )}
                                    >
                                        <div className="mt-0.5">
                                            <MessageSquare size={14} className="opacity-60" />
                                        </div>
                                        <div className="min-w-0 flex-1">
                                            <div className="text-sm font-medium truncate">{highlightText(r.title, tokens)}</div>
                                            <div className="text-xs text-muted-foreground truncate">
                                                {loadingIds.has(r.id) ? (
                                                    <span className="inline-flex items-center gap-1">
                                                        <Loader2 size={12} className="animate-spin" />
                                                        Loading content…
                                                    </span>
                                                ) : indexMap.get(r.id)?.indexed ? (
                                                    'Indexed'
                                                ) : (
                                                    'Title match'
                                                )}
                                            </div>
                                        </div>
                                    </button>
                                ))}
                            </div>
                        </ScrollArea>
                    </div>

                    {/* Preview */}
                    <div className="h-full min-h-0 overflow-hidden">
                        {!selectedItem ? (
                            <div className="h-full grid place-items-center text-sm text-muted-foreground">Start typing to search…</div>
                        ) : loadingIds.has(selectedItem.id) && !indexMap.get(selectedItem.id)?.indexed ? (
                            <div className="h-full grid place-items-center text-sm text-muted-foreground">
                                <span className="inline-flex items-center gap-2">
                                    <Loader2 className="animate-spin" size={14} /> Loading preview…
                                </span>
                            </div>
                        ) : (
                            <ScrollArea className="h-full">
                                <div ref={previewContainerRef} className="p-4 space-y-3">
                                    <div className="text-base font-semibold leading-tight">{selectedItem.title}</div>
                                    <div className="text-xs text-muted-foreground">Updated {new Date(selectedItem.updatedAt).toLocaleString()}</div>
                                    <div className="h-px bg-black/5 dark:bg-white/10 my-2" />
                                    {!previewMessages || previewMessages.length === 0 ? (
                                        <div className="text-sm text-muted-foreground">No messages to preview.</div>
                                    ) : (
                                        <div className="space-y-3">
                                            {previewMessages.map(m => {
                                                const full = extractText([m]);
                                                const snippet = snippetAroundMatch(full, tokens, 800);
                                                return (
                                                    <div key={m.id} className="text-sm">
                                                        <div className="text-[11px] uppercase tracking-wide text-muted-foreground mb-1">{m.message.role}</div>
                                                        <div className="whitespace-pre-wrap break-words leading-6">{highlightText(snippet, tokens)}</div>
                                                    </div>
                                                );
                                            })}
                                        </div>
                                    )}
                                </div>
                            </ScrollArea>
                        )}
                    </div>
                </div>

                {/* Footer / hint */}
                <div className="absolute bottom-2 left-1/2 -translate-x-1/2 text-[11px] text-muted-foreground bg-white/70 dark:bg-white/10 rounded-md px-2 py-1 border border-black/5 dark:border-white/10">
                    Ctrl+N / Ctrl+P to navigate • Enter/Ctrl+M to open • Esc to close
                </div>
            </div>
        </div>
    );
}

function extractText(messages: ChatMessage[]): string {
    const parts: string[] = [];
    for (const m of messages) {
        const msg: any = m.message as any;
        const segs = (msg?.parts as Array<{ type: string; text?: string }> | undefined) || (msg?.content as Array<{ type: string; text?: string }> | undefined);
        if (segs) {
            for (const p of segs) {
                if (p.type === 'text' && p.text) parts.push(p.text);
            }
        }
    }
    return parts.join('\n\n');
}

function tokenizeQuery(q: string): string[] {
    const tokens = q.trim().split(/\s+/).filter(Boolean).slice(0, 6);
    // de-duplicate, longer first to avoid sub-match overshadow
    const uniq = Array.from(new Set(tokens.map(t => t.toLowerCase())));
    return uniq.sort((a, b) => b.length - a.length);
}

function escapeRegExp(s: string) {
    return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

function highlightText(text: string, tokens: string[]) {
    if (!text) return text;
    if (!tokens.length) return text;
    const re = new RegExp(`(${tokens.map(escapeRegExp).join('|')})`, 'gi');
    const nodes: Array<string | JSX.Element> = [];
    let last = 0;
    let m: RegExpExecArray | null;
    while ((m = re.exec(text))) {
        if (m.index > last) nodes.push(text.slice(last, m.index));
        const match = text.substr(m.index, m[0].length);
        nodes.push(
            <mark key={`${m.index}-${m[0].length}`} className="search-highlight rounded px-0.5 bg-amber-300/60 dark:bg-amber-400/30 ring-1 ring-amber-500/30">
                {match}
            </mark>
        );
        last = m.index + m[0].length;
    }
    if (last < text.length) nodes.push(text.slice(last));
    return nodes;
}

function findFirstMatchMessageIndex(messages: ChatMessage[], tokens: string[]): number | null {
    if (!tokens.length) return null;
    const re = new RegExp(tokens.map(escapeRegExp).join('|'), 'i');
    for (let i = 0; i < messages.length; i++) {
        const text = extractText([messages[i]]);
        if (re.test(text)) return i;
    }
    return null;
}

function snippetAroundMatch(text: string, tokens: string[], maxLen = 800): string {
    if (!text) return '';
    if (!tokens.length) return text.slice(0, maxLen);
    const re = new RegExp(tokens.map(escapeRegExp).join('|'), 'i');
    const m = re.exec(text);
    if (!m) return text.slice(0, maxLen);
    const idx = m.index;
    const pad = Math.max(100, Math.floor((maxLen - m[0].length) / 2));
    const start = Math.max(0, idx - pad);
    const end = Math.min(text.length, idx + m[0].length + pad);
    const prefix = start > 0 ? '… ' : '';
    const suffix = end < text.length ? ' …' : '';
    return prefix + text.slice(start, end) + suffix;
}
