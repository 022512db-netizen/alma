import { describe, expect, it } from 'vitest';
import { dateRangeId, naturalDateRange, parseDateRangeId } from './dateRange';
import { formatReferenceUri, parseReferenceUri } from './core';

describe('absolute date references', () => {
    const now = new Date('2026-09-12T17:00:00Z');
    it('anchors this week and next Monday to the caller timezone and freezes the URI', () => {
        const week = naturalDateRange('本周', now, 'Asia/Shanghai')!;
        expect(week).toMatchObject({ startDate: '2026-09-07', endDate: '2026-09-14', startAt: '2026-09-06T16:00:00.000Z', endAt: '2026-09-13T16:00:00.000Z' });
        const monday = naturalDateRange('@下周一', now, 'Asia/Shanghai')!;
        expect(monday.startDate).toBe('2026-09-14');
        const uri = formatReferenceUri('date', dateRangeId(monday));
        expect(parseDateRangeId(parseReferenceUri(uri)!.id)).toEqual(monday);
    });
    it('resolves week-qualified weekdays (上/本/这/下 + 周/星期/礼拜) and rejects bare ones', () => {
        // 2026-09-12 (Saturday) in Asia/Shanghai; the week runs Monday 09-07 .. Sunday 09-13.
        expect(naturalDateRange('上周一', now, 'Asia/Shanghai')?.startDate).toBe('2026-08-31');
        expect(naturalDateRange('上周五', now, 'Asia/Shanghai')?.startDate).toBe('2026-09-04');
        expect(naturalDateRange('本周三', now, 'Asia/Shanghai')?.startDate).toBe('2026-09-09');
        expect(naturalDateRange('这周日', now, 'Asia/Shanghai')?.startDate).toBe('2026-09-13');
        expect(naturalDateRange('下周天', now, 'Asia/Shanghai')?.startDate).toBe('2026-09-20');
        expect(naturalDateRange('上星期二', now, 'Asia/Shanghai')?.startDate).toBe('2026-09-01');
        expect(naturalDateRange('下礼拜四', now, 'Asia/Shanghai')?.startDate).toBe('2026-09-17');
        expect(naturalDateRange('上星期', now, 'Asia/Shanghai')).toMatchObject({ startDate: '2026-08-31', endDate: '2026-09-07' });
        expect(naturalDateRange('周三', now, 'Asia/Shanghai')).toBeNull();
    });
    it('uses calendar midnights across DST rather than adding 24 hours', () => {
        const spring = naturalDateRange('2026-03-08', now, 'America/New_York')!;
        expect(Date.parse(spring.endAt) - Date.parse(spring.startAt)).toBe(23 * 3600000);
        const autumn = naturalDateRange('2026-11-01', now, 'America/New_York')!;
        expect(Date.parse(autumn.endAt) - Date.parse(autumn.startAt)).toBe(25 * 3600000);
    });
    it('does not roll invalid dates over or infer dates from unrelated text', () => {
        for (const value of ['2026-02-30', '2026-13-01', 'generate image', '今天是否完成了']) expect(naturalDateRange(value, now, 'Asia/Shanghai')).toBeNull();
        expect(naturalDateRange('今天', now, 'Invalid/Zone')).toBeNull();
    });
    it('handles fractional UTC offsets and year boundaries', () => {
        expect(naturalDateRange('明天', new Date('2026-12-31T06:00:00Z'), 'Asia/Kathmandu')).toMatchObject({
            startDate: '2027-01-01',
            startAt: '2026-12-31T18:15:00.000Z',
        });
    });
});
