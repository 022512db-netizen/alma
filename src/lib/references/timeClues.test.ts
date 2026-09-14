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
    it('supports month/year retrieval as ranges rather than clue points', () => {
        expect(naturalDateRange('下个月', new Date(sentAt), zone)).toMatchObject({ startDate: '2026-10-01', endDate: '2026-11-01' });
        expect(naturalDateRange('明年', new Date(sentAt), zone)).toMatchObject({ startDate: '2027-01-01', endDate: '2028-01-01' });
    });
});
