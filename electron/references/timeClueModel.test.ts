import { afterEach, describe, expect, it } from 'vitest';
import { looksTimeBearing, parseTimeCluesWithModel, setTimeClueTextGenerator } from './timeClueModel';

afterEach(() => setTimeClueTextGenerator(null));

const sentAt = '2026-09-14T06:00:00Z';
const answer = (json: string) => setTimeClueTextGenerator(async () => json);

describe('time clues read by the tool model', () => {
    it('is null without a generator, so the caller falls back to the grammar', async () => {
        expect(await parseTimeCluesWithModel('周一见', sentAt, 'Asia/Shanghai')).toBeNull();
    });
    it('hands the model the anchor as a local date with weekday and zone, and the chip-masked text', async () => {
        const prompts: string[] = [];
        setTimeClueTextGenerator(async (system, prompt) => {
            prompts.push(prompt);
            expect(system).toContain('Output ONLY a JSON array');
            return '[]';
        });
        const chip = '@[今天 · 2026-09-14 → 2026-09-15 exclusive](alma://date/2026-09-14..2026-09-15~Asia%2FShanghai)';
        const result = await parseTimeCluesWithModel(`${chip} 周一交稿`, sentAt, 'Asia/Shanghai');
        expect(JSON.parse(prompts[0])).toEqual({
            anchor: '2026-09-14 14:00 (Monday), time zone Asia/Shanghai',
            timeZoneKnown: true,
            text: `${' '.repeat(chip.length)} 周一交稿`,
        });
        // The chip is one clue of its own, never something the model reads.
        expect(result).toEqual({
            clues: [expect.objectContaining({ expression: '今天 · 2026-09-14 → 2026-09-15 exclusive', date: '2026-09-14', offset: 0 })],
            hasMore: false,
        });
        const unknown = await parseTimeCluesWithModel('周一交稿', sentAt, 'unknown');
        expect(JSON.parse(prompts[1])).toMatchObject({
            anchor: "2026-09-14T06:00:00.000Z (UTC instant; the sender's local time zone is unknown)",
            timeZoneKnown: false,
        });
        expect(unknown).toEqual({ clues: [], hasMore: false });
    });
    it('locates every expression in the text in order, with offset and quote, and drops what the text does not contain', async () => {
        answer(
            '```json\n[{"expression":"大后天","date":"2026-09-17"},{"expression":"周一上午十点","date":"2026-09-21","time":"10:00"},{"expression":"next Friday","date":"2026-09-18"},{"expression":"明天","date":"2026-09-15"}]\n```'
        );
        const text = '大后天出差。周一上午十点评审，then next friday demo。';
        const result = await parseTimeCluesWithModel(text, sentAt, 'Asia/Shanghai');
        expect(result).toEqual({
            hasMore: false,
            clues: [
                { expression: '大后天', date: '2026-09-17', endDate: null, time: null, offset: 0, quote: '大后天出差。' },
                { expression: '周一上午十点', date: '2026-09-21', endDate: null, time: '10:00', offset: 6, quote: '周一上午十点评审，then next friday demo。' },
                { expression: 'next friday', date: '2026-09-18', endDate: null, time: null, offset: 20, quote: '周一上午十点评审，then next friday demo。' },
            ],
        });
    });
    it('keeps a span only when it ends after it starts, and only with a start', async () => {
        answer(
            '[{"expression":"10月12日至10月14日","date":"2026-10-12","endDate":"2026-10-14"},{"expression":"下周","date":"2026-09-21","endDate":"2026-09-20"},{"expression":"月底","date":null,"endDate":"2026-09-30"}]'
        );
        const result = await parseTimeCluesWithModel('10月12日至10月14日施工，下周复盘，月底结算', sentAt, 'Asia/Shanghai');
        expect(result!.clues.map(c => [c.expression, c.date, c.endDate])).toEqual([
            ['10月12日至10月14日', '2026-10-12', '2026-10-14'],
            ['下周', '2026-09-21', null],
        ]);
    });

    it('drops what the model left undated when the zone is known (a frequency), keeps it when the zone is unknown', async () => {
        const raw = '[{"expression":"每周一次","date":null},{"expression":"明天","date":null}]';
        answer(raw);
        expect((await parseTimeCluesWithModel('每周一次例会，明天见', sentAt, 'Asia/Shanghai'))!.clues).toEqual([]);
        answer(raw);
        expect((await parseTimeCluesWithModel('每周一次例会，明天见', sentAt, null))!.clues.map(c => c.expression)).toEqual(['每周一次', '明天']);
    });
    it('rejects prose, malformed JSON and impossible values as no answer', async () => {
        answer('I could not find any dates.');
        expect(await parseTimeCluesWithModel('周一见', sentAt, 'Asia/Shanghai')).toBeNull();
        answer('[{"expression":"周一","date":"2026-13-01"}]');
        expect(await parseTimeCluesWithModel('周一见', sentAt, 'Asia/Shanghai')).toBeNull();
        answer('[{"expression":"周一","date":"2026-09-21","time":"25:00"}]');
        expect(await parseTimeCluesWithModel('周一见', sentAt, 'Asia/Shanghai')).toBeNull();
        answer('Sure! Here it is: [{"expression":"周一","date":"2026-09-21"}] Let me know.');
        expect(await parseTimeCluesWithModel('周一见', sentAt, 'Asia/Shanghai')).toMatchObject({ clues: [{ expression: '周一', date: '2026-09-21' }] });
        setTimeClueTextGenerator(async () => {
            throw new Error('offline');
        });
        expect(await parseTimeCluesWithModel('周一见', sentAt, 'Asia/Shanghai')).toBeNull();
    });
    it('never calls the model for text that cannot hold a time', async () => {
        let calls = 0;
        setTimeClueTextGenerator(async () => {
            calls++;
            return '[]';
        });
        expect(await parseTimeCluesWithModel('好的，收到', sentAt, 'Asia/Shanghai')).toEqual({ clues: [], hasMore: false });
        expect(await parseTimeCluesWithModel('ok thanks', sentAt, 'Asia/Shanghai')).toEqual({ clues: [], hasMore: false });
        expect(calls).toBe(0);
        expect(looksTimeBearing('周一')).toBe(true);
        expect(looksTimeBearing('next Friday')).toBe(true);
        expect(looksTimeBearing('来週の月曜日')).toBe(true);
        expect(looksTimeBearing('v2.0 release')).toBe(true);
        await parseTimeCluesWithModel('明天', sentAt, 'Asia/Shanghai');
        expect(calls).toBe(1);
    });
    it('reads at most two messages at a time', async () => {
        let running = 0;
        let peak = 0;
        setTimeClueTextGenerator(async () => {
            running++;
            peak = Math.max(peak, running);
            await new Promise(resolve => setTimeout(resolve, 5));
            running--;
            return '[]';
        });
        await Promise.all([1, 2, 3, 4, 5].map(n => parseTimeCluesWithModel(`明天 ${n}`, sentAt, 'Asia/Shanghai')));
        expect(peak).toBe(2);
    });
});
