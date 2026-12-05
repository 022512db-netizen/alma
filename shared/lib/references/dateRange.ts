export interface DateReferenceRange {
    startDate: string;
    endDate: string; // exclusive
    timeZone: string;
    startAt: string;
    endAt: string;
}
const dayMs = 86400000;
function dateParts(date: Date, timeZone: string) {
    const parts = new Intl.DateTimeFormat('en-CA', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(date);
    return `${parts.find(p => p.type === 'year')!.value}-${parts.find(p => p.type === 'month')!.value}-${parts.find(p => p.type === 'day')!.value}`;
}
function validDate(value: string): boolean {
    return (
        /^\d{4}-\d{2}-\d{2}$/.test(value) &&
        Number.isFinite(Date.parse(`${value}T00:00:00Z`)) &&
        new Date(`${value}T00:00:00Z`).toISOString().slice(0, 10) === value
    );
}
function midnight(value: string, timeZone: string): string {
    const target = Date.parse(`${value}T00:00:00Z`);
    let guess = target;
    const format = new Intl.DateTimeFormat('en-CA', {
        timeZone,
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        hourCycle: 'h23',
    });
    for (let i = 0; i < 4; i++) {
        const fields = Object.fromEntries(format.formatToParts(new Date(guess)).map(p => [p.type, p.value]));
        const observed = Date.parse(`${fields.year}-${fields.month}-${fields.day}T${fields.hour}:${fields.minute}:${fields.second}Z`);
        if (observed === target) return new Date(guess).toISOString();
        guess += target - observed;
    }
    throw new Error('Local midnight cannot be represented in this timezone');
}
export function dateRangeId(range: DateReferenceRange): string {
    return `${range.startDate}..${range.endDate}~${range.timeZone}`;
}
export function parseDateRangeId(id: string): DateReferenceRange | null {
    const match = /^(\d{4}-\d{2}-\d{2})\.\.(\d{4}-\d{2}-\d{2})~(.+)$/.exec(id);
    if (!match || !validDate(match[1]) || !validDate(match[2]) || match[1] >= match[2]) return null;
    try {
        return { startDate: match[1], endDate: match[2], timeZone: match[3], startAt: midnight(match[1], match[3]), endAt: midnight(match[2], match[3]) };
    } catch {
        return null;
    }
}
/** Exact date grammar, frozen on selection; never infer event/completion date from message date. */
export function naturalDateRange(query: string, now = new Date(), timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone): DateReferenceRange | null {
    try {
        // 星期/礼拜 are spelling variants of 周: 上星期三 ≡ 上周三.
        const value = query
            .trim()
            .replace(/^@/, '')
            .toLowerCase()
            .replace(/星期|礼拜/g, '周');
        const today = dateParts(now, timeZone);
        let start = Date.parse(`${today}T00:00:00Z`);
        let days = 1;
        const weekday = new Date(start).getUTCDay() || 7;
        if (['今天', 'today'].includes(value)) {
            /* today */
        } else if (['明天', 'tomorrow'].includes(value)) start += dayMs;
        else if (['昨天', 'yesterday'].includes(value)) start -= dayMs;
        else if (['本周', '这周', 'this week', '上周', 'last week', '下周', 'next week'].includes(value)) {
            start -= (weekday - 1) * dayMs;
            if (['上周', 'last week'].includes(value)) start -= 7 * dayMs;
            if (['下周', 'next week'].includes(value)) start += 7 * dayMs;
            days = 7;
        } else if (['本月', '这个月', 'this month', '下个月', 'next month'].includes(value)) {
            const date = new Date(start);
            const month = date.getUTCMonth() + (['下个月', 'next month'].includes(value) ? 1 : 0);
            start = Date.UTC(date.getUTCFullYear(), month, 1);
            days = (Date.UTC(date.getUTCFullYear(), month + 1, 1) - start) / dayMs;
        } else if (['今年', 'this year', '明年', 'next year'].includes(value)) {
            const year = new Date(start).getUTCFullYear() + (['明年', 'next year'].includes(value) ? 1 : 0);
            start = Date.UTC(year, 0, 1);
            days = (Date.UTC(year + 1, 0, 1) - start) / dayMs;
        } else {
            // Only week-qualified weekdays are unambiguous; a bare 周三 is not resolved.
            const weekDay = /^([上本这下])周([一二三四五六日天])$/.exec(value);
            if (weekDay) {
                const weekOffset = weekDay[1] === '上' ? -1 : weekDay[1] === '下' ? 1 : 0;
                start += (1 - weekday + weekOffset * 7 + '一二三四五六日'.indexOf(weekDay[2] === '天' ? '日' : weekDay[2])) * dayMs;
            } else if (validDate(value)) start = Date.parse(`${value}T00:00:00Z`);
            else return null;
        }
        return parseDateRangeId(`${new Date(start).toISOString().slice(0, 10)}..${new Date(start + days * dayMs).toISOString().slice(0, 10)}~${timeZone}`);
    } catch {
        return null;
    }
}
