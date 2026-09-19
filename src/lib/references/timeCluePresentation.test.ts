import { describe, expect, it } from 'vitest';
import { groupTimeClues, shiftCalendarDate, timeClueCoversDay, timeClueExcerpt, timeClueExcerptParts } from './timeCluePresentation';

describe('time clue presentation', () => {
    it('uses the relevant original clause instead of repeating the whole source', () => {
        const quote = '原文记录：明天下午三点开会；下周五交付；下个月复盘；明年规划。';
        expect(timeClueExcerpt({ quote, expression: '下周五' })).toBe('下周五交付');
        expect(timeClueExcerpt({ quote, expression: '明年' })).toBe('明年规划。');
        expect(timeClueExcerpt({ quote: '明天 09:30 只是候选，不表示已完成。', expression: '明天 09:30' })).toBe('明天 09:30 只是候选，不表示已完成。');
        expect(timeClueExcerpt({ quote: '未找到匹配的原文', expression: '明天' })).toBe('未找到匹配的原文');
    });
    it('shows reference chips by their label and splits the excerpt around the expression', () => {
        const quote = '@[今天 · 2026-09-15 → 2026-09-16 exclusive](alma://date/2026-09-15..2026-09-16~Asia%2FShanghai) 的记录';
        expect(timeClueExcerpt({ quote, expression: '今天' })).toBe('@今天 的记录');
        // A whole date chip as the clue: the mark covers the chip's words, never its machine range.
        expect(timeClueExcerptParts({ quote, expression: '今天 · 2026-09-15 → 2026-09-16 exclusive' })).toEqual({
            before: '@',
            expression: '今天',
            after: ' 的记录',
        });
        expect(
            timeClueExcerpt({
                quote: '看 @[本周 · 2026-09-14 → 2026-09-21 (exclusive)](alma://date/2026-09-14..2026-09-21~Asia%2FShanghai) 的安排',
                expression: '本周 · 2026-09-14 → 2026-09-21 (exclusive)',
            })
        ).toBe('看 @本周 的安排');
        expect(timeClueExcerptParts({ quote: '原文：明天下午三点开会；下周五交付', expression: '下周五' })).toEqual({
            before: '',
            expression: '下周五',
            after: '交付',
        });
        expect(timeClueExcerptParts({ quote: '未找到匹配的原文', expression: '明天' })).toEqual({ before: '未找到匹配的原文', expression: null, after: '' });
    });
    it('groups by calendar day and sorts clocks without mutating source order', () => {
        const clues = [
            { date: '2026-09-15', endDate: null, time: '15:00' },
            { date: null, endDate: null, time: null },
            { date: '2026-09-15', endDate: null, time: '09:30' },
            { date: '2026-09-14', endDate: null, time: null },
        ];
        const groups = groupTimeClues(clues);
        expect(groups.map(group => group.date)).toEqual(['2026-09-14', '2026-09-15', null]);
        expect(groups[1].clues.map(clue => clue.time)).toEqual(['09:30', '15:00']);
        expect(clues[0].time).toBe('15:00');
    });
    it('files spans that cover today under today and everything else under its start day', () => {
        const span = { date: '2026-10-12', endDate: '2026-10-14', time: null };
        expect(timeClueCoversDay(span, '2026-10-13')).toBe(true);
        expect(timeClueCoversDay(span, '2026-10-15')).toBe(false);
        expect(timeClueCoversDay({ date: null, endDate: null }, '2026-10-13')).toBe(false);
        expect(groupTimeClues([span], '2026-10-13').map(group => group.date)).toEqual(['2026-10-13']);
        expect(groupTimeClues([span], '2026-10-20').map(group => group.date)).toEqual(['2026-10-12']);
    });
    it('converts inclusive calendar endpoints across month/year and DST boundaries', () => {
        expect(shiftCalendarDate('2027-01-01', -1)).toBe('2026-12-31');
        expect(shiftCalendarDate('2026-03-08', 1)).toBe('2026-03-09');
        expect(shiftCalendarDate('2028-03-01', -1)).toBe('2028-02-29');
    });
});
