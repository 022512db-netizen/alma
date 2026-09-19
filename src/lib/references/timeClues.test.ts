import { describe, expect, it } from 'vitest';
import { extractTimeClues } from './timeClues';
import { naturalDateRange } from './dateRange';

const sentAt = '2026-09-14T06:00:00Z';
const zone = 'Asia/Shanghai';
describe('source-anchored time expression clues', () => {
    it('covers the exact user examples without turning weeks/months into fabricated clocks', () => {
        const { clues } = extractTimeClues('明天陪读。下周讨论。下周五交付。下个月旅行。明年规划。明天下午三点开会。', sentAt, zone);
        expect(clues.map(clue => [clue.date, clue.time])).toEqual([
            ['2026-09-15', null],
            ['2026-09-21', null],
            ['2026-09-25', null],
            ['2026-10-01', null],
            ['2027-01-01', null],
            ['2026-09-15', '15:00'],
        ]);
    });
    it('uses the original local day, including midnight, year rollover and DST', () => {
        expect(extractTimeClues('明天', '2026-12-31T17:00:00Z', zone).clues[0].date).toBe('2027-01-02');
        expect(extractTimeClues('明天', '2026-03-08T04:59:00Z', 'America/New_York').clues[0].date).toBe('2026-03-08');
        expect(extractTimeClues('下个月', '2026-12-31T06:00:00Z', zone).clues[0].date).toBe('2027-01-01');
    });
    it('never invents a relative anchor and still retains explicit absolute dates and clocks', () => {
        expect(extractTimeClues('明天下午三点。2026-09-25 15:30。2026年9月26日。', 'unknown', 'unknown').clues.map(clue => [clue.date, clue.time])).toEqual([
            [null, '15:00'],
            ['2026-09-25', '15:30'],
            ['2026-09-26', null],
        ]);
    });
    it('reads a date chip as one clue for its range and never scans a chip label or URI', () => {
        const day = '@[今天 · 2026-09-15 → 2026-09-16 exclusive](alma://date/2026-09-15..2026-09-16~Asia%2FShanghai)';
        const single = extractTimeClues(day, sentAt, zone).clues;
        expect(single).toEqual([
            { expression: '今天 · 2026-09-15 → 2026-09-16 exclusive', date: '2026-09-15', endDate: null, time: null, offset: 0, quote: day },
        ]);
        const week = extractTimeClues(
            '看 @[本周 · 2026-09-14 → 2026-09-21 (exclusive)](alma://date/2026-09-14..2026-09-21~Asia%2FShanghai) 的安排，明天 15:00 开会',
            sentAt,
            zone
        ).clues;
        expect(week.map(clue => [clue.date, clue.endDate, clue.time, clue.offset])).toEqual([
            ['2026-09-14', '2026-09-20', null, 2],
            ['2026-09-15', null, '15:00', 102],
        ]);
        // A thread chip whose title carries a date is a reference, not a clue.
        expect(extractTimeClues('见 @[2026-09-25 复盘](alma://thread/abc) 里的结论', sentAt, zone).clues).toEqual([]);
        // A chip between two dates is not a span connector.
        expect(extractTimeClues('2026-09-15至@[x](alma://thread/abc)2026-09-17', sentAt, zone).clues.map(clue => [clue.date, clue.endDate])).toEqual([
            ['2026-09-15', null],
            ['2026-09-17', null],
        ]);
    });
    it('retains multiple source offsets, verbatim context, promises and revised dates', () => {
        const text = '承诺下周五交付，但没完成。改到2026-09-28。明天，明天。';
        const { clues } = extractTimeClues(text, sentAt, zone);
        expect(clues).toHaveLength(4);
        for (const clue of clues) expect(text.includes(clue.quote)).toBe(true);
        expect(clues[0].quote).toContain('没完成');
        expect(clues[2].offset).not.toBe(clues[3].offset);
        expect(clues.every(clue => !('completed' in clue))).toBe(true);
    });
    it('validates real calendar dates and clock ranges and bounds dense input', () => {
        expect(extractTimeClues('2026-02-30 25:99。2026年13月1日。', sentAt, zone).clues.map(clue => [clue.date, clue.time])).toEqual([
            [null, null],
            [null, null],
        ]);
        expect(extractTimeClues('明天。'.repeat(5000), sentAt, zone)).toMatchObject({ hasMore: true, clues: expect.any(Array) });
        expect(extractTimeClues('明天。'.repeat(5000), sentAt, zone).clues).toHaveLength(128);
        expect(extractTimeClues('没有日期，也没有任务。', sentAt, zone).clues).toEqual([]);
    });
    it('resolves week-qualified weekdays from the original send week and skips bare or 周期 forms', () => {
        // sentAt is Monday 2026-09-14 in Asia/Shanghai.
        const { clues } = extractTimeClues('上周一立项，上周五评审，本周三复盘，这星期天休息，下礼拜二汇报。周五再说。上周期望。基本周期。', sentAt, zone);
        expect(clues.map(clue => [clue.expression, clue.date])).toEqual([
            ['上周一', '2026-09-07'],
            ['上周五', '2026-09-11'],
            ['本周三', '2026-09-16'],
            ['这星期天', '2026-09-20'],
            ['下礼拜二', '2026-09-22'],
        ]);
    });
    it('folds date spans into one clue with an inclusive end date', () => {
        const text = '计划于2026年10月12日至2026年10月14日进行施工。2026-11-01 - 2026-11-03 出差。10月20日到10月20日只有一天。明天到后天不定。';
        const { clues } = extractTimeClues(text, sentAt, zone);
        expect(clues.map(clue => [clue.expression, clue.date, clue.endDate])).toEqual([
            ['2026年10月12日至2026年10月14日', '2026-10-12', '2026-10-14'],
            ['2026-11-01 - 2026-11-03', '2026-11-01', '2026-11-03'],
            ['10月20日到10月20日', '2026-10-20', null],
            ['明天到后天', '2026-09-15', '2026-09-16'],
        ]);
        expect(clues[0].quote).toBe('计划于2026年10月12日至2026年10月14日进行施工。');
        // A reversed span is two separate clues, never a negative range.
        expect(extractTimeClues('2026-10-14至2026-10-12', sentAt, zone).clues.map(clue => clue.endDate)).toEqual([null, null]);
        // Without a resolvable anchor, relative spans stay two undated clues.
        expect(extractTimeClues('明天到后天', 'unknown', 'unknown').clues).toHaveLength(2);
    });
    it('supports month/year retrieval as ranges rather than clue points', () => {
        expect(naturalDateRange('下个月', new Date(sentAt), zone)).toMatchObject({ startDate: '2026-10-01', endDate: '2026-11-01' });
        expect(naturalDateRange('明年', new Date(sentAt), zone)).toMatchObject({ startDate: '2027-01-01', endDate: '2028-01-01' });
    });
});
