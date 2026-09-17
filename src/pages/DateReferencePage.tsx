import useSWR from 'swr';
import { useState, useRef, useEffect } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { ArrowLeft } from 'lucide-react';
import { referencesApiClient } from '@/services/referencesApiClient';
import { chatApiClient } from '@/services/chatApiClient';
import { formatReferenceUri } from '@/lib/references/core';
import { parseDateRangeId } from '@/lib/references/dateRange';
import { useI18n } from '@/hooks';
import type { DatedCronRun } from '../../electron/references/cronDateHistory';

interface DateSources {
    threads: Array<{ id: string; title: string; workspaceId: string | null; lastMessageAt: string }>;
    scheduledTasks: Array<{
        id: string;
        name: string;
        dueAt: string;
        threadId: string | null;
        recurring: boolean;
        projected: boolean;
        previouslyRun?: boolean;
    }>;
    workRecords?: {
        hasMore: boolean;
        facts: Array<{
            title: string;
            quote: string;
            state: string;
            eventDate: string | null;
            dueDate: string | null;
            completedDate: string | null;
            threadId: string;
            messageId: string;
            sentAt: string;
        }>;
    };
    scheduleErrors?: Array<{ id: string; error: string }>;
    schedulesHaveMore?: boolean;
    runHistory?: { runs: DatedCronRun[]; hasMore: boolean; errors: string[] };
    hasMore: boolean;
}
export function DateReferencePage() {
    const { rangeId = '' } = useParams();
    const navigate = useNavigate();
    // This page is reached from a reference ("view date records") and is a
    // dead end without the sidebar's help: an unsent draft has no thread to
    // click back to. Go back to where the reference was, or home when the
    // page was the first thing opened.
    const goBack = () => {
        const idx = (window.history.state as { idx?: number } | null)?.idx ?? 0;
        if (idx > 0) navigate(-1);
        else navigate('/');
    };
    const range = parseDateRangeId(rangeId);
    const validRange = Boolean(range);
    const { t, getCurrentLanguage } = useI18n();
    const dateLocale = getCurrentLanguage();
    const [calendarRequestedRange, setCalendarRequestedRange] = useState<string | null>(null);
    const calendarRequested = calendarRequestedRange === rangeId;
    const [indexing, setIndexing] = useState<string | null>(null);
    const [indexError, setIndexError] = useState<string | null>(null);
    const indexEpoch = useRef({ value: 0 });
    useEffect(() => {
        setIndexing(null);
        setIndexError(null);
        const epoch = indexEpoch.current;
        return () => {
            epoch.value++;
        };
    }, [rangeId]);
    const { data, error, isLoading, mutate } = useSWR(
        range ? ['date-reference', rangeId] : null,
        () => referencesApiClient.resolve(formatReferenceUri('date', rangeId)),
        { revalidateOnFocus: false }
    );
    const calendar = useSWR(calendarRequested && range ? ['date-calendar', rangeId] : null, () => referencesApiClient.dateCalendar(rangeId), {
        revalidateOnFocus: false,
        shouldRetryOnError: false,
    });
    useEffect(() => {
        if (!validRange) return;
        let pending: ReturnType<typeof setTimeout> | undefined;
        const unsubscribe = chatApiClient.addThreadListener(message => {
            if (
                ![
                    'cron_state_changed',
                    'sync_connected',
                    'message_added',
                    'message_updated',
                    'message_deleted',
                    'message_rollback',
                    'thread_updated',
                    'thread_deleted',
                    'thread_workspace_set',
                    'generation_completed',
                ].includes(message.type)
            )
                return;
            // Coalesce persisted state events, not streaming tokens. Do not re-read
            // calendars or run a semantic indexing model on background changes.
            if (pending !== undefined) return;
            pending = setTimeout(() => {
                pending = undefined;
                void mutate();
            }, 100);
        });
        return () => {
            unsubscribe();
            if (pending !== undefined) clearTimeout(pending);
        };
    }, [rangeId, validRange, mutate]);
    const indexThread = async (threadId: string) => {
        const epoch = ++indexEpoch.current.value;
        setIndexing(threadId);
        setIndexError(null);
        try {
            let offset = 0;
            let chunkOffset = 0;
            for (;;) {
                const page = await referencesApiClient.indexTime(threadId, offset, chunkOffset);
                if (epoch !== indexEpoch.current.value) return;
                if (page.nextOffset === null) break;
                offset = page.nextOffset;
                chunkOffset = page.nextChunkOffset || 0;
            }
            await mutate();
        } catch (error) {
            if (epoch === indexEpoch.current.value) setIndexError(error instanceof Error ? error.message : String(error));
        } finally {
            if (epoch === indexEpoch.current.value) setIndexing(null);
        }
    };
    const backButton = (
        <button
            type="button"
            onClick={goBack}
            className="mb-3 inline-flex items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
        >
            <ArrowLeft className="size-3.5" />
            {t('common.back')}
        </button>
    );
    if (!range)
        return (
            <div className="p-8">
                {backButton}
                <div>{t('dateReference.invalid')}</div>
            </div>
        );
    const sources = data?.payload as DateSources | undefined;
    return (
        <div className="h-full overflow-auto p-6">
            {backButton}
            <h1 className="text-lg font-semibold">
                {range.startDate} → {range.endDate}
            </h1>
            <p className="mt-1 text-xs text-muted-foreground">
                {range.timeZone} · {t('dateReference.endExclusive')}
            </p>
            <p className="my-4 rounded border bg-muted/30 p-3 text-sm text-muted-foreground">{t('dateReference.coverage')}</p>
            {isLoading && <p role="status">{t('common.loading')}</p>}
            {error && (
                <div role="alert">
                    {String(error)}{' '}
                    <button type="button" onClick={() => void mutate()}>
                        {t('dateReference.retry')}
                    </button>
                </div>
            )}
            {data && (
                <>
                    <h2 className="mb-2 mt-5 text-sm font-medium">{t('dateReference.conversations')}</h2>
                    {!sources?.threads?.length && <p className="text-sm text-muted-foreground">{t('dateReference.noConversations')}</p>}
                    <div className="space-y-2">
                        {sources?.threads?.map(thread => (
                            <div key={thread.id} className="rounded border p-3">
                                <Link to={`/chat/${thread.id}`} className="block hover:text-primary">
                                    <div className="truncate text-sm">{thread.title}</div>
                                    <time className="text-xs text-muted-foreground" dateTime={thread.lastMessageAt}>
                                        {new Date(thread.lastMessageAt).toLocaleString(dateLocale, { timeZone: range.timeZone })}
                                    </time>
                                </Link>
                                <button
                                    type="button"
                                    disabled={Boolean(indexing)}
                                    className="mt-2 text-xs text-primary disabled:opacity-50"
                                    onClick={() => void indexThread(thread.id)}
                                >
                                    {indexing === thread.id ? t('dateReference.indexing') : t('dateReference.indexOriginal')}
                                </button>
                            </div>
                        ))}
                    </div>
                    {sources?.hasMore && (
                        <p role="status" className="mt-2 text-sm text-amber-600">
                            {t('dateReference.moreSources')}
                        </p>
                    )}
                    {indexError && (
                        <p role="alert" className="mt-2 text-sm text-destructive">
                            {indexError}
                        </p>
                    )}
                    {indexing && (
                        <button
                            type="button"
                            className="mt-2 text-sm text-muted-foreground"
                            onClick={() => {
                                indexEpoch.current.value++;
                                setIndexing(null);
                            }}
                        >
                            {t('common.cancel')}
                        </button>
                    )}
                    <h2 className="mb-2 mt-5 text-sm font-medium">{t('dateReference.workRecords')}</h2>
                    <p className="mb-2 text-xs text-muted-foreground">{t('dateReference.workCoverage')}</p>
                    <div className="space-y-2">
                        {sources?.workRecords?.facts.map((fact, index) => (
                            <Link
                                key={`${fact.messageId}-${index}`}
                                to={`/chat/${fact.threadId}#msg-${encodeURIComponent(fact.messageId)}`}
                                className="block rounded border p-3 hover:bg-muted"
                            >
                                <div className="text-sm">
                                    {fact.title} · {t(`dateReference.states.${fact.state}`)}
                                </div>
                                <div className="mt-1 text-xs text-muted-foreground">
                                    {fact.eventDate && (
                                        <span>
                                            {t('dateReference.eventDate')}: {fact.eventDate} ·{' '}
                                        </span>
                                    )}
                                    {fact.dueDate && (
                                        <span>
                                            {t('dateReference.dueDate')}: {fact.dueDate} ·{' '}
                                        </span>
                                    )}
                                    {fact.completedDate && (
                                        <span>
                                            {t('dateReference.completedDate')}: {fact.completedDate}
                                        </span>
                                    )}
                                </div>
                                <blockquote className="mt-2 whitespace-pre-wrap border-l-2 pl-2 text-xs">{fact.quote}</blockquote>
                            </Link>
                        ))}
                    </div>
                    {sources?.workRecords?.hasMore && <p role="status">{t('dateReference.moreSources')}</p>}
                    <h2 className="mb-2 mt-5 text-sm font-medium">{t('dateReference.reminders')}</h2>
                    {!sources?.scheduledTasks?.length && <p className="text-sm text-muted-foreground">{t('dateReference.noReminders')}</p>}
                    <div className="space-y-2">
                        {sources?.scheduledTasks?.map(job => (
                            <div key={`${job.id}-${job.dueAt}`} className="rounded border p-3">
                                <div className="text-sm">
                                    {job.threadId ? <Link to={`/chat/${job.threadId}`}>{job.name}</Link> : job.name}{' '}
                                    {job.projected && <span className="text-xs text-muted-foreground">· {t('dateReference.projected')}</span>}
                                    {job.previouslyRun && <span className="text-xs text-muted-foreground">· {t('dateReference.previouslyRun')}</span>}
                                </div>
                                <time className="text-xs text-muted-foreground" dateTime={job.dueAt}>
                                    {new Date(job.dueAt).toLocaleString(dateLocale, { timeZone: range.timeZone })}
                                </time>
                            </div>
                        ))}
                    </div>
                    {sources?.schedulesHaveMore && <p role="status">{t('dateReference.moreSources')}</p>}
                    {sources?.scheduleErrors?.map(item => (
                        <p key={item.id} className="mt-2 text-xs text-muted-foreground">
                            {item.id}: {item.error}
                        </p>
                    ))}
                    <h2 className="mb-2 mt-5 text-sm font-medium">{t('dateReference.runHistory')}</h2>
                    <p className="mb-2 text-xs text-muted-foreground">{t('dateReference.runCoverage')}</p>
                    {sources?.runHistory?.runs.map(run => (
                        <div key={run.id} className="mb-2 rounded border p-3" data-run-id={run.id}>
                            <div className="text-sm">
                                {run.threadId ? <Link to={`/chat/${run.threadId}`}>{run.name}</Link> : run.name}
                                {' · '}
                                {t(`dateReference.runStates.${run.status}`)}
                            </div>
                            <div className="mt-1 text-xs text-muted-foreground">
                                {t('dateReference.runStarted')}:{' '}
                                <time dateTime={run.startedAt}>{new Date(run.startedAt).toLocaleString(dateLocale, { timeZone: range.timeZone })}</time>
                                {run.completedAt && (
                                    <>
                                        {' · '}
                                        {t('dateReference.runFinished')}:{' '}
                                        <time dateTime={run.completedAt}>
                                            {new Date(run.completedAt).toLocaleString(dateLocale, { timeZone: range.timeZone })}
                                        </time>
                                    </>
                                )}
                            </div>
                            {run.error && <p className="mt-2 whitespace-pre-wrap text-xs text-destructive">{run.error}</p>}
                            {run.resultPreview && <p className="mt-2 whitespace-pre-wrap text-xs">{run.resultPreview}</p>}
                            {run.previewTruncated && <p className="text-xs text-muted-foreground">{t('dateReference.runPreview')}</p>}
                        </div>
                    ))}
                    {sources?.runHistory?.hasMore && <p role="status">{t('dateReference.moreSources')}</p>}
                    {sources?.runHistory?.errors.map(message => (
                        <p key={message} role="alert" className="text-xs text-muted-foreground">
                            {message}
                        </p>
                    ))}
                    <h2 className="mb-2 mt-5 text-sm font-medium">{t('dateReference.calendar')}</h2>
                    {!calendarRequested && (
                        <button type="button" className="text-sm text-primary" onClick={() => setCalendarRequestedRange(rangeId)}>
                            {t('dateReference.readCalendar')}
                        </button>
                    )}
                    {calendar.isLoading && <p role="status">{t('common.loading')}</p>}
                    {(calendar.error || calendar.data?.error) && <p role="alert">{String(calendar.error || calendar.data?.error)}</p>}
                    {calendar.data?.hasMore && <p role="status">{t('dateReference.moreSources')}</p>}
                    {(calendar.error || calendar.data?.error) && (
                        <button type="button" className="text-sm text-primary" onClick={() => void calendar.mutate()}>
                            {t('dateReference.retry')}
                        </button>
                    )}
                    {calendar.data?.status === 'ok' && !calendar.data.events.length && (
                        <p className="text-sm text-muted-foreground">{t('dateReference.noCalendarEvents')}</p>
                    )}
                    {calendar.data?.events.map((event, index) => (
                        <div key={event.identifier || index} className="mb-2 rounded border p-3">
                            <div className="text-sm">{event.title}</div>
                            <div className="text-xs text-muted-foreground">
                                {event.calendar} · {new Date(event.startDate).toLocaleString(dateLocale, { timeZone: range.timeZone })} →{' '}
                                {new Date(event.endDate).toLocaleString(dateLocale, { timeZone: range.timeZone })}
                            </div>
                        </div>
                    ))}
                </>
            )}
        </div>
    );
}
