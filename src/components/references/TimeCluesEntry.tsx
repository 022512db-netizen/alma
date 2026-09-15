import { useEffect, useRef, useState } from 'react';
import { useLocation } from 'react-router-dom';
import useSWR, { useSWRConfig } from 'swr';
import { ArrowUpRight, CalendarClock, CheckCheck, ChevronDown, ChevronLeft, ChevronRight, Loader2, MessageSquare, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import { chatApiClient, referencesApiClient } from '@/services';
import { dateRangeId, naturalDateRange, parseDateRangeId } from '@/lib/references/dateRange';
import { groupTimeClues, shiftCalendarDate, timeClueCoversDay, timeClueExcerpt } from '@/lib/references/timeCluePresentation';
import { validMessageTimeZone } from '@/lib/conversationTime';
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
}: {
    clue: TimeClueResult['clues'][number];
    currentThread: boolean;
    unread: boolean;
    span: string | null;
    onOpen: () => void;
}) {
    const { t, getCurrentLanguage } = useI18n();
    const zone = validMessageTimeZone(clue.originalTimeZone);
    const sentAt = new Date(clue.originalSentAt);
    const sourceTime =
        zone && Number.isFinite(sentAt.getTime())
            ? new Intl.DateTimeFormat(getCurrentLanguage(), { dateStyle: 'medium', timeStyle: 'short', timeZone: zone }).format(sentAt)
            : clue.originalSentAt;
    return (
        <div className="group min-w-0 py-2 text-left">
            <button
                type="button"
                onClick={onOpen}
                className="flex w-full items-start gap-3 rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
                <span className="min-w-0 flex-1 break-words text-left text-sm leading-6">{timeClueExcerpt(clue)}</span>
                <span className="flex h-6 w-4 shrink-0 items-center justify-center">
                    {unread ? (
                        <span className="size-1.5 rounded-full bg-red-500" aria-label={t('timeClues.unreadOne')} />
                    ) : (
                        <ArrowUpRight
                            size={14}
                            className="text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 motion-reduce:transition-none"
                        />
                    )}
                </span>
            </button>
            <div className="mt-1 flex items-start justify-between gap-4 text-xs leading-5 text-muted-foreground">
                <details className="min-w-0 flex-1">
                    <summary className="flex cursor-pointer list-none items-center gap-1.5 rounded-sm outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
                        <MessageSquare size={11} className="shrink-0" />
                        <span className="min-w-0 truncate">{currentThread ? t('timeClues.currentThread') : clue.threadTitle || t('chat.newChat')}</span>
                        <ChevronDown size={11} className="shrink-0" />
                    </summary>
                    <div className="mt-2 border-l border-border pl-3">
                        <p className="mb-2 break-words">{clue.threadTitle || t('chat.newChat')}</p>
                        <p className="whitespace-pre-wrap break-words leading-relaxed">{clue.quote}</p>
                        <p className="mt-2 break-words text-[11px]">
                            {sourceTime} · {clue.originalTimeZone}
                        </p>
                        <button
                            type="button"
                            onClick={onOpen}
                            className="mt-2 inline-flex items-center gap-1 rounded-sm text-foreground hover:underline focus-visible:ring-2 focus-visible:ring-ring"
                        >
                            {t('timeClues.openSource')} <ArrowUpRight size={12} />
                        </button>
                    </div>
                </details>
                {span ? <span className="shrink-0 tabular-nums">{span}</span> : clue.time && <time className="shrink-0 tabular-nums">{clue.time}</time>}
            </div>
        </div>
    );
}

export function TimeCluesEntry() {
    const { t, getCurrentLanguage } = useI18n();
    const locale = getCurrentLanguage();
    const location = useLocation();
    const threadId = location.pathname.startsWith('/chat/') ? location.pathname.slice(6) : undefined;
    const openReference = useOpenReference();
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
    const dateGroups = groupTimeClues(data?.clues || [], today.startDate);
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
                <DialogContent className="flex max-h-[82vh] max-w-[600px] flex-col overflow-hidden">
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
                                        className="min-w-0 rounded-md border border-border bg-background px-2 py-1.5 text-foreground [color-scheme:light] dark:[color-scheme:dark]"
                                    />
                                </label>
                                <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs text-muted-foreground">
                                    {t('timeClues.end')}
                                    <input
                                        type="date"
                                        required
                                        value={draftEnd}
                                        onChange={event => setDraftEnd(event.target.value)}
                                        className="min-w-0 rounded-md border border-border bg-background px-2 py-1.5 text-foreground [color-scheme:light] dark:[color-scheme:dark]"
                                    />
                                </label>
                                <Button variant="secondary" size="sm" type="submit">
                                    {t('timeClues.apply')}
                                </Button>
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
                        {!isLoading && !error && data?.clues.length === 0 && (
                            <div className="flex min-h-24 flex-col items-center justify-center gap-3 text-center">
                                <CalendarClock size={24} className="text-muted-foreground/60" />
                                <p className="text-sm text-muted-foreground">{t('timeClues.empty')}</p>
                            </div>
                        )}
                        {groups.map((group, index) => (
                            <section key={group.date || 'unresolved'} className={cn(index > 0 && 'mt-3')}>
                                {ownCluesIncluded && group.date !== today.startDate && (index === 0 || groups[index - 1].date === today.startDate) && (
                                    <p className="mb-3 border-t border-border pt-3 text-xs text-muted-foreground">{t('timeClues.otherInThread')}</p>
                                )}
                                <h4 className="flex items-center gap-2 text-xs font-medium leading-5">
                                    {group.date === today.startDate
                                        ? t('timeClues.ranges.today')
                                        : group.date
                                          ? formatDate(group.date)
                                          : t('timeClues.unresolved')}
                                    {group.date === today.startDate && <span className="font-normal text-muted-foreground">{formatDate(group.date)}</span>}
                                </h4>
                                <div className="divide-y divide-border/50">
                                    {group.clues.map(clue => (
                                        <TimeClueRow
                                            key={clue.id}
                                            clue={clue}
                                            unread={!clue.seen && timeClueCoversDay(clue, today.startDate)}
                                            span={clue.endDate ? `${formatDate(clue.date!)} – ${formatDate(clue.endDate)}` : null}
                                            currentThread={clue.threadId === threadId}
                                            onOpen={() => {
                                                setOpen(false);
                                                void openReference(clue.sourceUri);
                                            }}
                                        />
                                    ))}
                                </div>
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
