import { useEffect, useRef, useState } from 'react';
import { useLocation } from 'react-router-dom';
import useSWR, { useSWRConfig } from 'swr';
import { CalendarClock, Loader2 } from 'lucide-react';
import { useI18n } from '@/hooks';
import { chatApiClient, referencesApiClient } from '@/services';
import { dateRangeId, naturalDateRange, parseDateRangeId } from '@/lib/references/dateRange';
import { useOpenReference } from './useOpenReference';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';

const todayRange = () => naturalDateRange('today')!;
const options = { dedupingInterval: 5000, revalidateOnFocus: false };

export function TimeCluesEntry() {
    const { t } = useI18n();
    const location = useLocation();
    const threadId = location.pathname.startsWith('/chat/') ? location.pathname.slice(6) : undefined;
    const openReference = useOpenReference();
    const { mutate } = useSWRConfig();
    const [open, setOpen] = useState(false);
    const [today, setToday] = useState(todayRange);
    const [rangeId, setRangeId] = useState(() => dateRangeId(todayRange()));
    const [offset, setOffset] = useState(0);
    const [seenError, setSeenError] = useState(false);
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
        if (!data) return;
        setSeenError(false);
        try {
            await referencesApiClient.markTimeCluesSeen(
                todayId,
                data.clues.filter(clue => clue.date === today.startDate).map(clue => clue.id)
            );
            await mutate(key => Array.isArray(key) && key[0] === 'time-clues');
        } catch {
            setSeenError(true);
        }
    };
    return (
        <>
            <button
                type="button"
                onClick={() => {
                    setOffset(0);
                    setOpen(true);
                }}
                className="flex w-full shrink-0 items-center gap-2 rounded-lg px-3 py-2 text-left text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
            >
                <CalendarClock size={14} className="shrink-0" />
                <span className="min-w-0 flex-1 truncate">{t('timeClues.title')}</span>
                {!!daily?.unread && <span className="size-1.5 shrink-0 rounded-full bg-red-500" aria-label={t('timeClues.unread', { count: daily.unread })} />}
            </button>
            <Dialog open={open} onOpenChange={setOpen}>
                <DialogContent className="max-w-xl px-6">
                    <DialogHeader>
                        <DialogTitle>{t('timeClues.title')}</DialogTitle>
                        <DialogDescription>{t('timeClues.description')}</DialogDescription>
                    </DialogHeader>
                    <div className="flex flex-wrap gap-2">
                        {['today', 'this week', 'next week'].map(value => (
                            <Button key={value} variant="outline" size="sm" onClick={() => selectRange(dateRangeId(naturalDateRange(value)!))}>
                                {t(`timeClues.ranges.${value}`)}
                            </Button>
                        ))}
                    </div>
                    <div className="flex flex-wrap gap-3 text-xs">
                        <label className="flex flex-col gap-1">
                            {t('timeClues.start')}
                            <input
                                type="date"
                                value={range.startDate}
                                className="rounded-md border bg-background px-2 py-1"
                                onChange={event => {
                                    const next = parseDateRangeId(`${event.target.value}..${range.endDate}~${range.timeZone}`);
                                    if (next) selectRange(dateRangeId(next));
                                }}
                            />
                        </label>
                        <label className="flex flex-col gap-1">
                            {t('timeClues.end')}
                            <input
                                type="date"
                                value={range.endDate}
                                className="rounded-md border bg-background px-2 py-1"
                                onChange={event => {
                                    const next = parseDateRangeId(`${range.startDate}..${event.target.value}~${range.timeZone}`);
                                    if (next) selectRange(dateRangeId(next));
                                }}
                            />
                        </label>
                    </div>
                    <p className="text-xs text-muted-foreground">
                        {range.timeZone}
                        {rangeId === todayId && threadId ? ` · ${t('timeClues.currentAndToday')}` : ''}
                    </p>
                    <div className="max-h-[50vh] min-h-24 overflow-y-auto" aria-live="polite">
                        {isLoading && <Loader2 className="mx-auto animate-spin" size={18} aria-label={t('common.loading')} />}
                        {error && (
                            <div className="text-sm text-destructive">
                                {t('timeClues.failed')}{' '}
                                <Button variant="ghost" size="sm" onClick={() => void refresh()}>
                                    {t('common.retry')}
                                </Button>
                            </div>
                        )}
                        {!isLoading && !error && data?.clues.length === 0 && <p className="py-6 text-sm text-muted-foreground">{t('timeClues.empty')}</p>}
                        {data?.clues.map(clue => (
                            <button
                                key={clue.id}
                                type="button"
                                className="mb-1 block w-full rounded-lg p-3 text-left hover:bg-muted"
                                onClick={() => {
                                    setOpen(false);
                                    void openReference(clue.sourceUri);
                                }}
                            >
                                <div className="flex items-center gap-2 text-xs font-medium">
                                    <span>
                                        {clue.date || t('timeClues.unresolved')}
                                        {clue.time ? ` ${clue.time}` : ''}
                                    </span>
                                    {!clue.seen && clue.date === today.startDate && <span className="size-1.5 rounded-full bg-red-500" />}
                                </div>
                                <p className="mt-1 whitespace-pre-wrap break-words text-sm">{clue.quote}</p>
                                <p className="mt-1 truncate text-xs text-muted-foreground">
                                    {clue.threadTitle || t('chat.newChat')} · {clue.originalSentAt} · {clue.originalTimeZone}
                                </p>
                            </button>
                        ))}
                    </div>
                    <div className="flex flex-wrap gap-2">
                        <Button variant="outline" size="sm" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 50))}>
                            {t('timeClues.previous')}
                        </Button>
                        <Button variant="outline" size="sm" disabled={!data?.hasMore} onClick={() => setOffset(data?.nextOffset || 0)}>
                            {t('timeClues.next')}
                        </Button>
                        <Button
                            variant="ghost"
                            size="sm"
                            disabled={!data?.clues.some(clue => clue.date === today.startDate && !clue.seen)}
                            onClick={() => void markSeen()}
                        >
                            {t('timeClues.markSeen')}
                        </Button>
                    </div>
                    {seenError && <p className="text-xs text-destructive">{t('timeClues.seenFailed')}</p>}
                    <p className="text-xs text-muted-foreground">{t('timeClues.coverage')}</p>
                </DialogContent>
            </Dialog>
        </>
    );
}
