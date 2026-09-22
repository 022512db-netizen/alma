import { ChevronLeft, ChevronRight } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { shiftCalendarDate } from '@/lib/references/timeCluePresentation';
import { cn } from '@/lib/utils';

// Sunday = 0. Chromium exposes the locale's week start; Monday when it can't.
function firstWeekday(locale: string): number {
    try {
        const info = (new Intl.Locale(locale) as { getWeekInfo?: () => { firstDay: number } }).getWeekInfo?.();
        if (info?.firstDay) return info.firstDay % 7;
    } catch {
        /* fall through */
    }
    return 1;
}

function shiftMonth(month: string, by: number): string {
    const [year, index] = month.split('-').map(Number);
    return new Date(Date.UTC(year, index - 1 + by, 1)).toISOString().slice(0, 7);
}

/**
 * One month of days to pick a range from, in the dialog's own type: the
 * month named with its arrows right after it, weekday initials, six rows
 * always so moving between months never changes the height. The first
 * click anchors the range and the second closes it; the caller owns both
 * so the tab label and this grid tell the same story.
 */
export function RangeCalendar({
    locale,
    today,
    month,
    start,
    end,
    anchor,
    marks,
    onMonth,
    onPick,
    labels,
}: {
    locale: string;
    today: string;
    /** YYYY-MM */
    month: string;
    /** Inclusive range, shown when there is no anchor. */
    start: string;
    end: string;
    /** First day of a range being picked, if one click is in. */
    anchor: string | null;
    /** Days with a time clue (blue) or a scheduled task (green). Presence only. */
    marks?: { clueDays: string[]; cronDays: string[] };
    onMonth: (month: string) => void;
    onPick: (date: string) => void;
    labels: { previousMonth: string; nextMonth: string };
}) {
    const first = `${month}-01`;
    const lead = (new Date(`${first}T00:00:00Z`).getUTCDay() - firstWeekday(locale) + 7) % 7;
    const gridStart = shiftCalendarDate(first, -lead);
    const cells = Array.from({ length: 42 }, (_, index) => shiftCalendarDate(gridStart, index));
    const weekday = new Intl.DateTimeFormat(locale, { weekday: 'narrow', timeZone: 'UTC' });
    const full = new Intl.DateTimeFormat(locale, { dateStyle: 'full', timeZone: 'UTC' });
    const title = new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${first}T00:00:00Z`));
    const lo = anchor ?? start;
    const hi = anchor ?? end;
    const clueDays = new Set(marks?.clueDays);
    const cronDays = new Set(marks?.cronDays);
    return (
        <div className="w-fit text-xs">
            <div className="flex items-center gap-1 pl-1 text-sm">
                <span className="font-medium text-foreground">{title}</span>
                <Button variant="ghost" size="icon-xs" aria-label={labels.previousMonth} onClick={() => onMonth(shiftMonth(month, -1))}>
                    <ChevronLeft size={14} />
                </Button>
                <Button variant="ghost" size="icon-xs" aria-label={labels.nextMonth} onClick={() => onMonth(shiftMonth(month, 1))}>
                    <ChevronRight size={14} />
                </Button>
            </div>
            <div className="mt-2 grid grid-cols-7">
                {cells.slice(0, 7).map(date => (
                    <span key={date} className="flex h-6 items-center justify-center text-muted-foreground" aria-hidden>
                        {weekday.format(new Date(`${date}T00:00:00Z`))}
                    </span>
                ))}
                {cells.map((date, index) => {
                    const inMonth = date.startsWith(month);
                    const isStart = date === lo;
                    const isEnd = date === hi;
                    const between = date > lo && date < hi;
                    return (
                        <button
                            key={date}
                            type="button"
                            aria-label={full.format(new Date(`${date}T00:00:00Z`))}
                            aria-pressed={isStart || isEnd || between}
                            onClick={() => onPick(date)}
                            className={cn(
                                'relative h-8 w-9 tabular-nums outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
                                isStart || isEnd
                                    ? 'rounded-md bg-foreground font-medium text-background'
                                    : between
                                      ? 'bg-muted text-foreground'
                                      : cn('rounded-md hover:bg-muted', inMonth ? 'text-foreground' : 'text-muted-foreground/50'),
                                between && index % 7 === 0 && 'rounded-l-md',
                                between && index % 7 === 6 && 'rounded-r-md',
                                date === today && 'underline decoration-current/40 decoration-1 underline-offset-2'
                            )}
                        >
                            {Number(date.slice(8))}
                            {(clueDays.has(date) || cronDays.has(date)) && (
                                <span
                                    className={cn('pointer-events-none absolute inset-x-0 bottom-px flex justify-center gap-[3px]', !inMonth && 'opacity-50')}
                                    aria-hidden
                                >
                                    {clueDays.has(date) && <span className="size-[3px] rounded-full bg-sky-500/80" />}
                                    {cronDays.has(date) && <span className="size-[3px] rounded-full bg-emerald-500/80" />}
                                </span>
                            )}
                        </button>
                    );
                })}
            </div>
        </div>
    );
}
