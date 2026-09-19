import { useEffect, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import useSWR, { useSWRConfig } from 'swr';
import { AlarmClock, ArrowUpRight, CalendarClock, CheckCheck, ChevronDown, ChevronLeft, ChevronRight, Loader2, MessageSquare, Users, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import { chatApiClient, referencesApiClient } from '@/services';
import { dateRangeId, naturalDateRange, parseDateRangeId } from '@/lib/references/dateRange';
import { groupTimeClues, shiftCalendarDate, timeClueCoversDay, timeClueExcerptParts } from '@/lib/references/timeCluePresentation';
import { cn } from '@/lib/utils';
import type { TimeClueResult } from '@/services/referencesApiClient';
import { useOpenReference } from './useOpenReference';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog';

const todayRange = () => naturalDateRange('today')!;
const options = { dedupingInterval: 5000, revalidateOnFocus: false };

function formatDay(date: string, locale: string, includeYear: boolean) {
    return new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric', ...(includeYear ? { year: 'numeric' } : {}), timeZone: 'UTC' }).format(
        new Date(`${date}T00:00:00Z`)
    );
}

function TimeClueRow({
    clue,
    currentThread,
    unread,
    span,
    onOpen,
    onIgnore,
}: {
    clue: TimeClueResult['clues'][number];
    currentThread: boolean;
    unread: boolean;
    span: string | null;
    onOpen: () => void;
    onIgnore: () => void;
}) {
    const { t } = useI18n();
    const excerpt = timeClueExcerptParts(clue);
    const when = span ?? clue.time;
    // One row, one gesture: the whole clue is the link back to its source.
    // The excerpt is the clue; the matched expression is marked in place so
    // the eye lands on the date without a second label; the source line
    // underneath names the conversation and the clock/span the clue resolved
    // to. Unread sits in the left gutter like an inbox, never on the far edge.
    // "Ignore" is a sibling of the link, not a child (a button can't nest a
    // button), and only shows itself on hover so the row stays one gesture at
    // rest; the hover tint therefore lives on the row, not on the link.
    return (
        <li className="group relative -mx-3 flex items-start rounded-lg transition-colors hover:bg-muted/50 focus-within:bg-muted/50 motion-reduce:transition-none">
            {/* Centred in the strip between the scroll box's `px-6` edge and the
                row's hover bleed (`-mx-3`); in rem because UI density scales both,
                and a px offset overshot the padding and got clipped by overflow. */}
            {unread && <span className="absolute -left-[0.5625rem] top-[1.1875rem] size-1.5 rounded-full bg-red-500" aria-label={t('timeClues.unreadOne')} />}
            <button
                type="button"
                onClick={onOpen}
                className="flex min-w-0 flex-1 items-start gap-3 rounded-lg py-2.5 pl-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
                <span className="min-w-0 flex-1">
                    <span className="block break-words text-left text-sm leading-6 text-foreground">
                        {excerpt.before}
                        {excerpt.expression && (
                            <mark className="rounded-[3px] bg-foreground/[0.08] px-1 py-px font-medium text-foreground">{excerpt.expression}</mark>
                        )}
                        {excerpt.after}
                    </span>
                    <span className="mt-1 flex items-center gap-1.5 text-xs leading-5 text-muted-foreground">
                        {/* A team post names who addressed me and in which channel; its
                            source is on the host, so the row opens the Team page. */}
                        {clue.team ? (
                            <>
                                <Users size={11} className="shrink-0" />
                                <span className="min-w-0 truncate">
                                    {t('timeClues.teamSource', { author: clue.team.author, channel: clue.team.channelTitle })}
                                </span>
                            </>
                        ) : (
                            <>
                                <MessageSquare size={11} className="shrink-0" />
                                <span className="min-w-0 truncate">{currentThread ? t('timeClues.currentThread') : clue.threadTitle || t('chat.newChat')}</span>
                            </>
                        )}
                        {when && (
                            <>
                                <span aria-hidden className="text-muted-foreground/50">
                                    ·
                                </span>
                                <span className="shrink-0 tabular-nums">{when}</span>
                            </>
                        )}
                    </span>
                </span>
            </button>
            {/* The row's one hover-revealed word; an open-arrow beside it read as
                its icon, so the link keeps only the row tint as its affordance. */}
            <button
                type="button"
                onClick={onIgnore}
                className="mt-2.5 shrink-0 rounded-md px-3 text-xs leading-6 text-muted-foreground opacity-0 outline-none transition-opacity hover:text-foreground focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring group-hover:opacity-100 group-focus-within:opacity-100 motion-reduce:transition-none"
            >
                {t('timeClues.ignore')}
            </button>
        </li>
    );
}

function ScheduledTaskRow({ task, currentThread, onOpen }: { task: TimeClueResult['scheduled'][number]; currentThread: boolean; onOpen: () => void }) {
    const { t } = useI18n();
    // Same shape as a clue row — the task's name where the excerpt goes, and a
    // source line that says what it is, which conversation asked for it and
    // when it is due. No unread dot: a schedule is something the user set,
    // not something that arrived.
    return (
        <li className="relative">
            <button
                type="button"
                onClick={onOpen}
                className="group -mx-3 flex w-[calc(100%+1.5rem)] items-start gap-3 rounded-lg px-3 py-2.5 text-left outline-none transition-colors hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none"
            >
                <span className="min-w-0 flex-1">
                    <span className="block break-words text-left text-sm leading-6 text-foreground">{task.name}</span>
                    <span className="mt-1 flex items-center gap-1.5 text-xs leading-5 text-muted-foreground">
                        <AlarmClock size={11} className="shrink-0" />
                        <span className="shrink-0">{t('timeClues.scheduledTask')}</span>
                        {task.threadId && (
                            <>
                                <span aria-hidden className="text-muted-foreground/50">
                                    ·
                                </span>
                                <span className="min-w-0 truncate">{currentThread ? t('timeClues.currentThread') : task.threadTitle || t('chat.newChat')}</span>
                            </>
                        )}
                        <span aria-hidden className="text-muted-foreground/50">
                            ·
                        </span>
                        <span className="shrink-0 tabular-nums">{task.time}</span>
                        {task.fired && (
                            <>
                                <span aria-hidden className="text-muted-foreground/50">
                                    ·
                                </span>
                                <span className="shrink-0">{t('timeClues.scheduledFired')}</span>
                            </>
                        )}
                    </span>
                </span>
                <ArrowUpRight
                    size={14}
                    className="mt-1.5 shrink-0 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100 motion-reduce:transition-none"
                />
            </button>
        </li>
    );
}

export function TimeCluesEntry() {
    const { t, getCurrentLanguage } = useI18n();
    const locale = getCurrentLanguage();
    const location = useLocation();
    const threadId = location.pathname.startsWith('/chat/') ? location.pathname.slice(6) : undefined;
    const openReference = useOpenReference();
    const navigate = useNavigate();
    const { mutate } = useSWRConfig();
    const [open, setOpen] = useState(false);
    const [today, setToday] = useState(todayRange);
    const [rangeId, setRangeId] = useState(() => dateRangeId(todayRange()));
    const [offset, setOffset] = useState(0);
    const [seenError, setSeenError] = useState(false);
    const [markingSeen, setMarkingSeen] = useState(false);
    const [aboutOpen, setAboutOpen] = useState(false);
    const [customOpen, setCustomOpen] = useState(false);
    const [dateError, setDateError] = useState(false);
    const [draftStart, setDraftStart] = useState('');
    const [draftEnd, setDraftEnd] = useState('');
    const todayId = dateRangeId(today);
    const previousDay = useRef(todayId);
    const { data: daily } = useSWR(['time-clues', todayId], () => referencesApiClient.timeClues(todayId), options);
    const {
        data,
        error,
        isLoading,
        mutate: refresh,
    } = useSWR(
        open ? ['time-clues', rangeId, threadId, offset] : null,
        () => referencesApiClient.timeClues(rangeId, rangeId === todayId ? threadId : undefined, offset),
        options
    );
    const range = parseDateRangeId(rangeId)!;
    const ownCluesIncluded = rangeId === todayId && Boolean(threadId);
    // Clues and scheduled one-shots share the date groups, ordered by time
    // within a day; a reminder set for 15:00 sits next to a message that
    // mentioned "下午三点".
    const entries = [
        ...(data?.clues || []).map(clue => ({ kind: 'clue' as const, ...clue })),
        ...(data?.scheduled || []).map(task => ({ kind: 'scheduled' as const, ...task })),
    ];
    const dateGroups = groupTimeClues(entries, today.startDate);
    const groups = ownCluesIncluded
        ? [...dateGroups.filter(group => group.date === today.startDate), ...dateGroups.filter(group => group.date !== today.startDate)]
        : dateGroups;
    const hasVisibleUnread = !!data?.clues.some(clue => timeClueCoversDay(clue, today.startDate) && !clue.seen);
    const formatDate = (date: string) => formatDay(date, locale, date.slice(0, 4) !== today.startDate.slice(0, 4));

    useEffect(() => {
        let timer: ReturnType<typeof setTimeout>;
        const update = () => {
            const next = todayRange();
            const previousId = previousDay.current;
            const nextId = dateRangeId(next);
            if (nextId !== previousId) {
                previousDay.current = nextId;
                setRangeId(current => (current === previousId ? nextId : current));
                setOffset(0);
                setToday(next);
            }
            clearTimeout(timer);
            timer = setTimeout(update, Math.max(1000, Date.parse(next.endAt) - Date.now() + 100));
        };
        const visible = () => {
            if (document.visibilityState === 'visible') {
                update();
                void mutate(key => Array.isArray(key) && key[0] === 'time-clues');
            }
        };
        update();
        document.addEventListener('visibilitychange', visible);
        const unsubscribe = chatApiClient.addThreadListener(message => {
            // User inserts include steering and CLI callers. Do not re-fetch
            // for every assistant stream insert/delta.
            if (message.type === 'message_added' && (message.data as { message?: { role?: string } })?.message?.role !== 'user') return;
            if (
                [
                    'time_clues_changed',
                    'time_clues_seen',
                    // Scheduled one-shots are read live: an edit, cancel or
                    // removal has to move or drop its row right away.
                    'cron_state_changed',
                    'message_added',
                    'message_deleted',
                    'message_updated',
                    'message_rollback',
                    'thread_updated',
                    'sync_connected',
                ].includes(message.type)
            )
                void mutate(key => Array.isArray(key) && key[0] === 'time-clues');
        });
        return () => {
            clearTimeout(timer);
            unsubscribe();
            document.removeEventListener('visibilitychange', visible);
        };
    }, [mutate]);

    const selectRange = (id: string) => {
        setRangeId(id);
        setOffset(0);
    };
    // The row leaves at once; the server then confirms or the list reloads.
    const ignoreClue = async (id: string) => {
        await refresh(current => current && { ...current, clues: current.clues.filter(clue => clue.id !== id) }, { revalidate: false });
        try {
            await referencesApiClient.ignoreTimeClue(id);
        } finally {
            await mutate(key => Array.isArray(key) && key[0] === 'time-clues');
        }
    };
    const markSeen = async () => {
        if (!data || markingSeen) return;
        setMarkingSeen(true);
        setSeenError(false);
        try {
            await referencesApiClient.markTimeCluesSeen(
                todayId,
                data.clues.filter(clue => timeClueCoversDay(clue, today.startDate)).map(clue => clue.id)
            );
            await mutate(key => Array.isArray(key) && key[0] === 'time-clues');
        } catch {
            setSeenError(true);
        } finally {
            setMarkingSeen(false);
        }
    };
    return (
        <>
            {/* Owns its geometry so the entry sits at the same indent/width/top gap in every
                sidebar mode; hosts mount it directly under the titlebar strip, not inside
                their (differently padded) list containers. */}
            <div className="shrink-0 px-2 pb-1 pt-2">
                <button
                    type="button"
                    onClick={() => {
                        setOffset(0);
                        setOpen(true);
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
                >
                    <CalendarClock size={14} className="shrink-0" />
                    <span className="min-w-0 flex-1 truncate">{t('timeClues.title')}</span>
                    {!!daily?.unread && (
                        <span className="size-1.5 shrink-0 rounded-full bg-red-500" aria-label={t('timeClues.unread', { count: daily.unread })} />
                    )}
                </button>
            </div>
            <Dialog open={open} onOpenChange={setOpen}>
                {/* Anchored to the top, not centred: a centred dialog whose height
                    follows the list slides the range tabs up and down with every
                    switch and the user chases them (Windows user report). Pinned
                    here the header and tabs never move; only the bottom edge does. */}
                <DialogContent className="mt-[9vh] flex max-h-[82vh] max-w-[600px] flex-col self-start overflow-hidden">
                    <div className="flex shrink-0 items-start justify-between gap-4 px-6 pb-3 pt-5">
                        <div>
                            <DialogTitle className="text-lg font-semibold">{t('timeClues.title')}</DialogTitle>
                            <DialogDescription className="mt-1.5 text-xs leading-relaxed">{t('timeClues.description')}</DialogDescription>
                        </div>
                        <Button variant="ghost" size="icon-xs" aria-label={t('common.close')} onClick={() => setOpen(false)}>
                            <X size={16} />
                        </Button>
                    </div>
                    <div className="shrink-0 border-b border-border px-6 pb-3">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="inline-flex rounded-lg bg-muted/60 p-1">
                                {['today', 'this week', 'next week'].map(value => {
                                    const id = dateRangeId(naturalDateRange(value)!);
                                    return (
                                        <button
                                            key={value}
                                            type="button"
                                            aria-pressed={rangeId === id}
                                            onClick={() => {
                                                selectRange(id);
                                                setCustomOpen(false);
                                            }}
                                            className={cn(
                                                'rounded-md px-3 py-1.5 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
                                                rangeId === id
                                                    ? 'bg-background font-medium text-foreground shadow-sm'
                                                    : 'text-muted-foreground hover:text-foreground'
                                            )}
                                        >
                                            {t(`timeClues.ranges.${value}`)}
                                        </button>
                                    );
                                })}
                            </div>
                            <button
                                type="button"
                                aria-expanded={customOpen}
                                onClick={() => {
                                    setDraftStart(range.startDate);
                                    setDraftEnd(shiftCalendarDate(range.endDate, -1));
                                    setDateError(false);
                                    setCustomOpen(!customOpen);
                                }}
                                className="inline-flex items-center gap-1.5 rounded-md py-1.5 text-xs text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                            >
                                <CalendarClock size={13} />
                                {t('timeClues.custom')}
                                <ChevronDown size={12} />
                            </button>
                        </div>
                        {customOpen && (
                            <form
                                className="mt-3 flex flex-wrap items-end gap-2"
                                onSubmit={event => {
                                    event.preventDefault();
                                    const next =
                                        draftStart && draftEnd ? parseDateRangeId(`${draftStart}..${shiftCalendarDate(draftEnd, 1)}~${range.timeZone}`) : null;
                                    setDateError(!next);
                                    if (next) {
                                        selectRange(dateRangeId(next));
                                        setCustomOpen(false);
                                    }
                                }}
                            >
                                <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs text-muted-foreground">
                                    {t('timeClues.start')}
                                    <input
                                        type="date"
                                        required
                                        value={draftStart}
                                        onChange={event => setDraftStart(event.target.value)}
                                        className="h-7 min-w-0 rounded-md border border-border bg-background px-2 text-foreground [color-scheme:light] dark:[color-scheme:dark]"
                                    />
                                </label>
                                <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs text-muted-foreground">
                                    {t('timeClues.end')}
                                    <input
                                        type="date"
                                        required
                                        value={draftEnd}
                                        onChange={event => setDraftEnd(event.target.value)}
                                        className="h-7 min-w-0 rounded-md border border-border bg-background px-2 text-foreground [color-scheme:light] dark:[color-scheme:dark]"
                                    />
                                </label>
                                {/* Same type size and height as the two date inputs it
                                    sits beside; a density-managed Button renders taller
                                    and in a bigger face than the fields (user report). */}
                                <button
                                    type="submit"
                                    className="h-7 rounded-md border border-border bg-muted/60 px-3 text-xs font-medium text-foreground outline-none transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none"
                                >
                                    {t('timeClues.apply')}
                                </button>
                                {dateError && <p className="w-full text-xs text-destructive">{t('timeClues.invalidRange')}</p>}
                            </form>
                        )}
                    </div>
                    <div className="min-h-32 overflow-y-auto px-6 py-4" aria-live="polite">
                        {isLoading && (
                            <div className="flex min-h-24 items-center justify-center">
                                <Loader2 className="animate-spin motion-reduce:animate-none" size={18} aria-label={t('common.loading')} />
                            </div>
                        )}
                        {error && (
                            <div className="text-sm text-destructive">
                                {t('timeClues.failed')}{' '}
                                <Button variant="ghost" size="sm" onClick={() => void refresh()}>
                                    {t('common.retry')}
                                </Button>
                            </div>
                        )}
                        {!isLoading && !error && data && entries.length === 0 && (
                            <div className="flex min-h-24 flex-col items-center justify-center gap-3 text-center">
                                <CalendarClock size={24} className="text-muted-foreground/60" />
                                <p className="text-sm text-muted-foreground">{t('timeClues.empty')}</p>
                            </div>
                        )}
                        {groups.map((group, index) => (
                            <section key={group.date || 'unresolved'} className={cn(index > 0 && 'mt-5')}>
                                {ownCluesIncluded && group.date !== today.startDate && (index === 0 || groups[index - 1].date === today.startDate) && (
                                    <p className="mb-3 border-t border-border pt-3 text-xs text-muted-foreground">{t('timeClues.otherInThread')}</p>
                                )}
                                <h4 className="flex items-baseline gap-2 text-xs font-medium leading-5 text-foreground/90">
                                    {group.date === today.startDate
                                        ? t('timeClues.ranges.today')
                                        : group.date
                                          ? formatDate(group.date)
                                          : t('timeClues.unresolved')}
                                    {group.date === today.startDate && <span className="font-normal text-muted-foreground">{formatDate(group.date)}</span>}
                                </h4>
                                <ul className="mt-1 divide-y divide-border/50">
                                    {group.clues.map(entry =>
                                        entry.kind === 'scheduled' ? (
                                            <ScheduledTaskRow
                                                key={entry.id}
                                                task={entry}
                                                currentThread={entry.threadId === threadId}
                                                onOpen={() => {
                                                    setOpen(false);
                                                    void openReference(entry.threadUri ?? entry.uri);
                                                }}
                                            />
                                        ) : (
                                            <TimeClueRow
                                                key={entry.id}
                                                clue={entry}
                                                unread={!entry.seen && timeClueCoversDay(entry, today.startDate)}
                                                span={entry.endDate ? `${formatDate(entry.date!)} – ${formatDate(entry.endDate)}` : null}
                                                currentThread={entry.threadId === threadId}
                                                onOpen={() => {
                                                    setOpen(false);
                                                    if (entry.team)
                                                        navigate('/team', {
                                                            state: { jump: { threadId: entry.team.threadId, slot: entry.team.slotId }, nonce: Date.now() },
                                                        });
                                                    else void openReference(entry.sourceUri);
                                                }}
                                                onIgnore={() => void ignoreClue(entry.id)}
                                            />
                                        )
                                    )}
                                </ul>
                            </section>
                        ))}
                    </div>
                    <div className="shrink-0 border-t border-border px-6 py-3">
                        {(offset > 0 || data?.hasMore) && (
                            <div className="mb-2 flex items-center justify-between">
                                <Button variant="ghost" size="sm" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 50))}>
                                    <ChevronLeft size={14} />
                                    {t('timeClues.previous')}
                                </Button>
                                <Button variant="ghost" size="sm" disabled={!data?.hasMore} onClick={() => setOffset(data?.nextOffset || 0)}>
                                    {t('timeClues.next')}
                                    <ChevronRight size={14} />
                                </Button>
                            </div>
                        )}
                        {/* The toggle and the mark-seen action share one row and never shrink; the
                            expanded hint always spans the full width below them instead of being
                            squeezed into whatever column the action leaves over. */}
                        <div className="text-xs leading-5 text-muted-foreground">
                            <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
                                <button
                                    type="button"
                                    aria-expanded={aboutOpen}
                                    onClick={() => setAboutOpen(value => !value)}
                                    className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-sm outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                                >
                                    <ChevronDown size={12} className={cn('shrink-0 transition-transform', !aboutOpen && '-rotate-90')} />
                                    {t('timeClues.about')}
                                </button>
                                {hasVisibleUnread && (
                                    <button
                                        type="button"
                                        disabled={markingSeen}
                                        onClick={() => void markSeen()}
                                        className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
                                    >
                                        {markingSeen ? <Loader2 size={13} className="animate-spin motion-reduce:animate-none" /> : <CheckCheck size={13} />}
                                        {t('timeClues.markSeen')}
                                    </button>
                                )}
                            </div>
                            {aboutOpen && (
                                <div>
                                    <p className="mt-2 leading-relaxed">{t('timeClues.coverage')}</p>
                                    <p className="mt-1">
                                        {range.timeZone}
                                        {ownCluesIncluded ? ` · ${t('timeClues.currentAndToday')}` : ''}
                                    </p>
                                    <p className="mt-1">
                                        {formatDate(range.startDate)}
                                        {range.endDate !== shiftCalendarDate(range.startDate, 1)
                                            ? ` – ${formatDate(shiftCalendarDate(range.endDate, -1))}`
                                            : ''}
                                    </p>
                                </div>
                            )}
                        </div>
                        {seenError && <p className="mt-2 text-xs text-destructive">{t('timeClues.seenFailed')}</p>}
                    </div>
                </DialogContent>
            </Dialog>
        </>
    );
}
