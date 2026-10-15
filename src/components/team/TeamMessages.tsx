import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { CornerUpLeft } from 'lucide-react';
import { Response } from '@/components/ai-elements/response';
import { LoadingOrb } from '@/components/ui/loading-orb';
import { useI18n } from '@/hooks';
import i18n from '@/lib/i18n';
import { teamApiClient, type TeamMessage } from '@/services/teamApiClient';
import { cn } from '@/lib/utils';
import { AlmaAvatar, PersonAvatar } from './TeamAvatar';
import { authorOf, imagesOf, textOf } from './teamText';

/**
 * 频道消息流 — one timeline for people and the team's Alma. Rows from the
 * same author within a few minutes fold into one group so a burst of short
 * posts reads as one voice, not a stack of headers; the day changes as a
 * quiet rule across the column.
 */

function toolCount(m: TeamMessage): number {
    return (m.parts || []).filter(p => typeof p?.type === 'string' && (p.type.startsWith('tool-') || p.type === 'dynamic-tool')).length;
}

function timeOf(iso: string): string {
    const d = new Date(iso);
    return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
}

function dayOf(iso: string): string {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    const today = new Date();
    const yesterday = new Date(today);
    yesterday.setDate(today.getDate() - 1);
    if (d.toDateString() === today.toDateString()) return i18n.t('team.common.today');
    if (d.toDateString() === yesterday.toDateString()) return i18n.t('team.messages.yesterday');
    return d.toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric' });
}

const GROUP_WINDOW_MS = 5 * 60 * 1000;

interface Row {
    message: TeamMessage;
    /** First message of an author group — carries avatar and name. */
    head: boolean;
    /** First message of a day — preceded by the date rule. */
    day: string | null;
}

function layout(messages: TeamMessage[]): Row[] {
    const rows: Row[] = [];
    let prev: TeamMessage | null = null;
    let prevDay = '';
    for (const m of messages) {
        const day = dayOf(m.timestamp);
        const newDay = day !== prevDay;
        const sameAuthor =
            prev &&
            prev.role === m.role &&
            (prev.metadata.teamAuthor?.memberId ?? null) === (m.metadata.teamAuthor?.memberId ?? null) &&
            !m.metadata.replyToSlotId &&
            new Date(m.timestamp).getTime() - new Date(prev.timestamp).getTime() < GROUP_WINDOW_MS;
        rows.push({ message: m, head: newDay || !sameAuthor, day: newDay ? day : null });
        prev = m;
        prevDay = day;
    }
    return rows;
}

// Where the reader left each channel: `'bottom'` while they were following
// the tail, otherwise the offset they had scrolled up to. Module-level so it
// survives leaving the Team page and coming back, like Slack.
const positions = new Map<string, number | 'bottom'>();

export interface TeamMessagesProps {
    /** The channel the messages belong to (rows carry it as `threadId`). */
    channelId: string | null;
    messages: TeamMessage[];
    generating: boolean;
    myId: string | null;
    loading: boolean;
    error: string | null;
    empty: ReactNode;
    /** Reply to a message; with `quote`, to one passage of it the person selected. */
    onReply: (m: TeamMessage, quote?: string) => void;
    /** A slot to scroll to and flash once the list has it (arriving from search). */
    highlightSlot?: string | null;
    onHighlighted?: () => void;
    /** Current avatar per member — history follows a member's profile, the way it does in Slack. */
    avatars?: Record<string, string | null>;
}

export function TeamMessages({
    channelId,
    messages,
    generating,
    myId,
    loading,
    error,
    empty,
    onReply,
    highlightSlot,
    onHighlighted,
    avatars,
}: TeamMessagesProps) {
    const { t, getCurrentLanguage } = useI18n();
    const language = getCurrentLanguage();
    // Day labels are translated — recompute them when the language changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    const rows = useMemo(() => layout(messages), [messages, language]);
    const bySlot = useMemo(() => {
        const map = new Map<string, TeamMessage>();
        for (const m of messages) map.set(m.metadata.slotId ?? m.id, m);
        return map;
    }, [messages]);

    // Stay pinned to the bottom while new rows arrive, unless the reader scrolled up.
    const listRef = useRef<HTMLDivElement>(null);
    const pinnedRef = useRef(true);
    // The channel whose rows have not been placed yet. The list is one
    // instance across channel switches, so without this a channel opened
    // after scrolling up in another one inherited that offset and showed its
    // first posts (user report: "every thread back at turn one").
    const placeRef = useRef<string | null>(null);
    useEffect(() => {
        placeRef.current = channelId;
        pinnedRef.current = true;
    }, [channelId]);
    useLayoutEffect(() => {
        const el = listRef.current;
        if (!el) return;
        // Rows of the channel being placed have arrived (the page swaps the
        // array a render after the id changes, so check the rows themselves).
        if (placeRef.current !== null && messages.length > 0 && messages[0].threadId === placeRef.current) {
            const saved = positions.get(placeRef.current);
            placeRef.current = null;
            if (typeof saved === 'number') {
                pinnedRef.current = false;
                el.scrollTop = saved;
                return;
            }
            pinnedRef.current = true;
        }
        if (pinnedRef.current) el.scrollTop = el.scrollHeight;
    }, [messages, generating]);
    // Content that grows after the rows are in (code highlighting, images,
    // late fonts) would otherwise leave a pinned list stranded mid-way.
    const contentRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const el = listRef.current;
        const content = contentRef.current;
        if (!el || !content || typeof ResizeObserver === 'undefined') return;
        const ro = new ResizeObserver(() => {
            if (pinnedRef.current) el.scrollTop = el.scrollHeight;
        });
        ro.observe(content);
        return () => ro.disconnect();
    }, []);
    const onScroll = () => {
        const el = listRef.current;
        if (!el) return;
        pinnedRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 48;
        // Only a placed channel records where the reader is; the clamp scroll
        // that fires while rows are swapped out belongs to nobody.
        if (channelId && placeRef.current === null) positions.set(channelId, pinnedRef.current ? 'bottom' : el.scrollTop);
    };

    const last = messages[messages.length - 1];
    // The answer is on its way but no assistant row has arrived yet.
    const pendingAnswer = generating && (!last || last.role !== 'assistant');
    const jumpTo = (slot: string): boolean => {
        const el = listRef.current?.querySelector<HTMLElement>(`[data-slot-id="${CSS.escape(slot)}"]`);
        if (!el) return false;
        pinnedRef.current = false;
        el.scrollIntoView({ block: 'center', behavior: 'smooth' });
        el.classList.add('team-row-flash');
        setTimeout(() => el.classList.remove('team-row-flash'), 1200);
        return true;
    };
    useEffect(() => {
        if (!highlightSlot || loading) return;
        if (jumpTo(highlightSlot)) onHighlighted?.();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [highlightSlot, loading, messages]);

    const selection = useRowSelection(listRef, bySlot);

    return (
        <div ref={listRef} onScroll={onScroll} className="min-h-0 flex-1 overflow-y-auto px-6">
            {selection && (
                <div
                    role="toolbar"
                    onMouseDown={e => e.preventDefault()}
                    style={{ position: 'fixed', top: selection.top, left: selection.left, transform: 'translateX(-50%)', zIndex: 60 }}
                    className="rounded-md border border-border bg-popover text-xs font-medium text-popover-foreground shadow-md"
                >
                    <button
                        type="button"
                        onClick={() => {
                            window.getSelection()?.removeAllRanges();
                            onReply(selection.message, selection.text);
                        }}
                        className="flex items-center gap-1.5 rounded-md px-2 py-1 transition-colors hover:bg-muted"
                    >
                        <CornerUpLeft size={12} />
                        {t('team.messages.replyToThis')}
                    </button>
                </div>
            )}
            {loading && messages.length === 0 && (
                <div className="flex h-full items-center justify-center text-xs text-muted-foreground">{t('common.loading')}</div>
            )}
            {error && <div className="py-6 text-xs text-destructive">{error}</div>}
            {!loading && !error && messages.length === 0 && !pendingAnswer && <div className="flex h-full items-center justify-center">{empty}</div>}

            <div ref={contentRef} className="mx-auto max-w-3xl pb-4 pt-2">
                {rows.map(({ message: m, head, day }) => {
                    const isAlma = m.role === 'assistant';
                    const name = authorOf(m);
                    const mine = !isAlma && m.metadata.teamAuthor?.memberId === myId;
                    const replied = m.metadata.replyToSlotId ? bySlot.get(m.metadata.replyToSlotId) : undefined;
                    const text = textOf(m);
                    const tools = isAlma ? toolCount(m) : 0;
                    const streaming = generating && isAlma && m.id === last?.id;
                    const slot = m.metadata.slotId ?? m.id;
                    const authorId = m.metadata.teamAuthor?.memberId;
                    const avatar = (authorId && avatars?.[authorId]) ?? m.metadata.teamAuthor?.avatar ?? null;
                    return (
                        <div key={m.id}>
                            {day && (
                                <div className="flex items-center gap-3 py-4 text-[11px] text-muted-foreground">
                                    <span className="h-px flex-1 bg-border/60" />
                                    <span>{day}</span>
                                    <span className="h-px flex-1 bg-border/60" />
                                </div>
                            )}
                            <div
                                data-slot-id={slot}
                                className={cn(
                                    'group relative -mx-3 flex gap-3 rounded-lg px-3 transition-colors hover:bg-muted/30',
                                    head ? 'mt-3 py-1' : 'py-0.5'
                                )}
                            >
                                <div className="w-7 shrink-0 pt-0.5">
                                    {head ? (
                                        isAlma ? (
                                            <AlmaAvatar size={28} />
                                        ) : (
                                            <PersonAvatar name={name} avatar={avatar} size={28} />
                                        )
                                    ) : (
                                        <span className="block pt-0.5 text-right text-[10px] leading-4 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100">
                                            {timeOf(m.timestamp)}
                                        </span>
                                    )}
                                </div>
                                <div className="min-w-0 flex-1">
                                    {head && (
                                        <div className="flex items-baseline gap-2 text-xs leading-5">
                                            <span className={cn('font-medium', mine || isAlma ? 'text-foreground' : 'text-foreground/90')}>{name}</span>
                                            <span className="text-muted-foreground">{timeOf(m.timestamp)}</span>
                                            {!isAlma && <ReplyAffordance onClick={() => onReply(m)} />}
                                        </div>
                                    )}
                                    {!head && !isAlma && (
                                        <div className="absolute right-3 top-0.5">
                                            <ReplyAffordance onClick={() => onReply(m)} />
                                        </div>
                                    )}
                                    {replied && (
                                        // A quoted reply shows the passage it points at; a plain one, the start of the message.
                                        <button
                                            type="button"
                                            onClick={() => jumpTo(replied.metadata.slotId ?? replied.id)}
                                            className={cn(
                                                'mb-1 mt-0.5 flex max-w-full items-baseline gap-1.5 border-l-2 border-border pl-2 text-left text-xs text-muted-foreground transition-colors hover:border-foreground/40 hover:text-foreground',
                                                m.metadata.quote ? 'overflow-hidden' : 'truncate'
                                            )}
                                        >
                                            <span className="shrink-0 font-medium">{authorOf(replied)}</span>
                                            {m.metadata.quote ? (
                                                <span className="line-clamp-3 whitespace-pre-wrap">{m.metadata.quote}</span>
                                            ) : (
                                                <span className="truncate">{textOf(replied).slice(0, 160)}</span>
                                            )}
                                        </button>
                                    )}
                                    {isAlma ? (
                                        <div className="text-sm leading-6">
                                            {tools > 0 && <div className="text-xs text-muted-foreground">{t('team.messages.usedTools', { count: tools })}</div>}
                                            <Response isStreaming={streaming}>{text}</Response>
                                        </div>
                                    ) : (
                                        text && <div className="whitespace-pre-wrap break-words text-sm leading-6">{text}</div>
                                    )}
                                    <MessageImages message={m} />
                                </div>
                            </div>
                        </div>
                    );
                })}
                {pendingAnswer && (
                    <div className="mt-3 flex items-center gap-3 px-0 py-1">
                        <AlmaAvatar size={28} />
                        <div className="flex items-center gap-2 text-xs text-muted-foreground">
                            <LoadingOrb kind="thinking" label={t('team.common.almaAnswering')} cssSize={16} />
                            <span>{t('team.messages.almaAnsweringEllipsis')}</span>
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
}

/** Images posted with a message — a quiet row; click opens one in the lightbox the private chat uses. */
function MessageImages({ message }: { message: TeamMessage }) {
    const { t } = useI18n();
    const images = imagesOf(message);
    if (images.length === 0) return null;
    const open = (index: number) => {
        if (typeof window === 'undefined' || !window.lightboxWindow?.open) return;
        void window.lightboxWindow
            .open({
                images: images.map((img, i) => ({
                    id: `${message.id}-${i}`,
                    url: teamApiClient.resolveFileUrl(img.url),
                    mediaType: img.mediaType,
                    filename: img.filename,
                })),
                currentIndex: index,
            })
            .catch(err => console.error('Failed to open image in lightbox:', err));
    };
    return (
        <div className="mt-1 flex flex-wrap gap-2">
            {images.map((img, i) => {
                const url = teamApiClient.resolveFileUrl(img.url);
                const name = img.filename ?? t('team.messages.imageN', { n: i + 1 });
                return (
                    <button
                        key={`${img.url}-${i}`}
                        type="button"
                        onClick={() => open(i)}
                        className="block overflow-hidden rounded-lg border border-border/60 transition-colors hover:border-foreground/30"
                        title={name}
                    >
                        <img src={url} alt={name} loading="lazy" draggable={false} className="block max-h-72 max-w-[min(100%,420px)] object-contain" />
                    </button>
                );
            })}
        </div>
    );
}

const MIN_QUOTE_CHARS = 3;
const MAX_QUOTE_CHARS = 2000;

function rowSlotOf(node: Node | null): string | null {
    let el: HTMLElement | null = node instanceof HTMLElement ? node : (node?.parentElement ?? null);
    while (el) {
        const slot = el.getAttribute('data-slot-id');
        if (slot) return slot;
        el = el.parentElement;
    }
    return null;
}

/**
 * A text selection inside one message row — the anchor for a quoted reply.
 * Same gesture the private chat uses for @snippet: select, and a small
 * affordance appears above the selection. Anything spanning rows, or made
 * inside the composer, is not an anchor.
 */
function useRowSelection(listRef: React.RefObject<HTMLDivElement>, bySlot: Map<string, TeamMessage>) {
    const [state, setState] = useState<{ message: TeamMessage; text: string; left: number; top: number } | null>(null);
    useEffect(() => {
        let raf = 0;
        const evaluate = () => {
            const sel = window.getSelection();
            const list = listRef.current;
            if (!sel || sel.isCollapsed || sel.rangeCount === 0 || !list) return setState(null);
            const range = sel.getRangeAt(0);
            if (!list.contains(range.commonAncestorContainer)) return setState(null);
            const text = sel.toString().trim();
            if (text.length < MIN_QUOTE_CHARS || text.length > MAX_QUOTE_CHARS) return setState(null);
            const start = rowSlotOf(range.startContainer);
            if (!start || start !== rowSlotOf(range.endContainer)) return setState(null);
            const message = bySlot.get(start);
            const rect = range.getBoundingClientRect();
            if (!message || (rect.width === 0 && rect.height === 0)) return setState(null);
            setState({
                message,
                text,
                left: Math.min(Math.max(60, rect.left + rect.width / 2), window.innerWidth - 60),
                top: Math.max(8, rect.top - 36),
            });
        };
        const onMouseUp = () => {
            cancelAnimationFrame(raf);
            raf = requestAnimationFrame(() => setTimeout(evaluate, 0));
        };
        const onKeyUp = (e: KeyboardEvent) => {
            if (e.shiftKey || e.key === 'Shift') onMouseUp();
        };
        const onSelectionChange = () => {
            const sel = window.getSelection();
            if (!sel || sel.isCollapsed) setState(null);
        };
        const onScroll = () => setState(null);
        document.addEventListener('mouseup', onMouseUp);
        document.addEventListener('keyup', onKeyUp);
        document.addEventListener('selectionchange', onSelectionChange);
        window.addEventListener('scroll', onScroll, true);
        return () => {
            cancelAnimationFrame(raf);
            document.removeEventListener('mouseup', onMouseUp);
            document.removeEventListener('keyup', onKeyUp);
            document.removeEventListener('selectionchange', onSelectionChange);
            window.removeEventListener('scroll', onScroll, true);
        };
    }, [listRef, bySlot]);
    return state;
}

/** Revealed on hover — sits right after the name and time, not at the row's edge. */
function ReplyAffordance({ onClick }: { onClick: () => void }) {
    const { t } = useI18n();
    return (
        <button
            type="button"
            aria-label={t('team.messages.reply')}
            title={t('team.messages.reply')}
            onClick={onClick}
            className="inline-flex items-center gap-1 text-[11px] text-muted-foreground opacity-0 transition-opacity hover:text-foreground focus-visible:opacity-100 group-hover:opacity-100"
        >
            <CornerUpLeft size={11} />
            {t('team.messages.replyLower')}
        </button>
    );
}
