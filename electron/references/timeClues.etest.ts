import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { DatabaseService } from '../database-sqlite';
import { acknowledgeTimeClues, ignoreTimeClue, indexMessageTimeClues, readTimeClues } from './timeClues';
import { setTimeClueTextGenerator } from './timeClueModel';
import { parseDateRangeId } from '../../shared/lib/references/dateRange';

let db: DatabaseService;
const range = parseDateRangeId('2026-09-14..2026-09-15~Asia/Shanghai')!;
beforeEach(async () => {
    // Seen receipts are keyed by the current local day; pin it to the fixture's day.
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-09-14T04:00:00Z'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = join(mkdtempSync(join(tmpdir(), 'alma-time-clues-')), 'test.db');
    await db.initialize();
});
afterEach(() => {
    setTimeClueTextGenerator(null);
    db.close();
    vi.useRealTimers();
});
const add = (text: string, role: 'user' | 'assistant' = 'user', metadata: Record<string, unknown> = {}) => {
    const thread = db.createThread('source');
    const [message] = db.addMessage(thread.id, { id: `source-${thread.id}`, role, parts: [{ type: 'text', text }] }, { appendToActivePath: true, metadata });
    return { thread, message };
};
describe('time clues real SQLite provenance and shared receipts', () => {
    it('freezes relative dates on source time and reanchors only when origin metadata is corrected', () => {
        const { message, thread } = add('明天下午三点核查。', 'user', { sentAtTimeZone: 'Asia/Shanghai' });
        db.getSqlite()!.prepare('UPDATE chat_messages SET created_at=? WHERE id=?').run('2026-09-14T06:00:00Z', message.id);
        db.updateMessageMetadata(message.id, { sentAtTimeZone: 'Asia/Shanghai' });
        expect(readTimeClues(db, range, thread.id).clues[0]).toMatchObject({ date: '2026-09-15', time: '15:00', originalSentAt: '2026-09-14T06:00:00Z' });
        db.updateMessageMetadata(message.id, { sentAtTimeZone: 'America/Los_Angeles' });
        expect(readTimeClues(db, range, thread.id).clues[0]).toMatchObject({ date: '2026-09-14', originalTimeZone: 'America/Los_Angeles' });
        db.updateMessageMetadata(message.id, { sentAtTimeZone: 'unknown' });
        expect(readTimeClues(db, range, thread.id).clues[0].date).toBeNull();
        expect(readTimeClues(db, range).clues).toEqual([]);
    });
    it('indexes human source expressions once and shares seen state across threads', () => {
        const a = add('2026-09-14 15:00 检查。2026-09-25 承诺。');
        indexMessageTimeClues(db, a.message.id);
        indexMessageTimeClues(db, a.message.id);
        const own = readTimeClues(db, range, a.thread.id);
        expect(own.clues).toHaveLength(2);
        expect(own.unread).toBe(1);
        expect(own.clues[0]).toMatchObject({ date: '2026-09-14', time: '15:00' });
        expect(own.clues[0].sourceUri).toContain(a.thread.id);
        acknowledgeTimeClues(db, range.startDate, [own.clues[0].id]);
        expect(readTimeClues(db, range).unread).toBe(0);
        add('2026-09-14 新线索。');
        expect(readTimeClues(db, range).unread).toBe(1);
        expect(readTimeClues(db, range, 'another-thread').clues).toHaveLength(2);
    });
    it('re-reads messages whose clues were scanned out of a chip label or URI, once, keeping surviving receipts', () => {
        const chip = '@[今天 · 2026-09-14 → 2026-09-15 exclusive](alma://date/2026-09-14..2026-09-15~Asia%2FShanghai)';
        const { message, thread } = add(`${chip} 2026-09-25 复盘`);
        const sqlite = db.getSqlite()!;
        // What the old grammar left behind: the chip's own row plus one per ISO day inside it.
        const stale = (expression: string, offset: number) =>
            JSON.stringify({ expression, date: '2026-09-14', endDate: null, time: null, offset, quote: `${chip} 2026-09-25 复盘` });
        sqlite.prepare('DELETE FROM time_clue_repairs').run();
        sqlite
            .prepare('INSERT INTO message_time_clues(id,message_id,thread_id,date,end_date,clue) VALUES(?,?,?,?,?,?)')
            .run('stale-a', message.id, thread.id, '2026-09-14', null, stale('2026-09-14', 8));
        sqlite
            .prepare('INSERT INTO message_time_clues(id,message_id,thread_id,date,end_date,clue) VALUES(?,?,?,?,?,?)')
            .run('stale-b', message.id, thread.id, '2026-09-14', null, stale('2026-09-14', 60));
        const kept = readTimeClues(db, range, thread.id).clues.find(clue => clue.expression.startsWith('今天'))!.id;
        acknowledgeTimeClues(db, range.startDate, ['stale-a', kept]);
        db.close();
        db = new DatabaseService();
        (db as unknown as { dbPath: string }).dbPath = sqlite.name;
        return db.initialize().then(() => {
            const after = readTimeClues(db, range, thread.id);
            expect(after.clues.map(clue => clue.expression)).toEqual(['今天 · 2026-09-14 → 2026-09-15 exclusive', '2026-09-25']);
            expect(db.getSqlite()!.prepare('SELECT clue_id FROM time_clue_seen ORDER BY clue_id').all()).toEqual([{ clue_id: kept }]);
            expect(db.getSqlite()!.prepare('SELECT name FROM time_clue_repairs').all()).toEqual([{ name: 'chips' }]);
        });
    });
    it('edits replace source bindings; unrelated usage metadata must not clear seen state', () => {
        const { message } = add('2026-09-14 旧日期。');
        const id = readTimeClues(db, range).clues[0].id;
        acknowledgeTimeClues(db, range.startDate, [id]);
        db.updateMessageMetadata(message.id, { usage: { inputTokens: 1 } });
        expect(readTimeClues(db, range)).toMatchObject({ unread: 0, clues: [expect.objectContaining({ id })] });
        db.updateMessageContent(message.id, { id: 'updated', role: 'user', parts: [{ type: 'text', text: '2026-09-25 新日期。' }] });
        expect(readTimeClues(db, range).clues).toEqual([]);
        const future = parseDateRangeId('2026-09-21..2026-09-28~Asia/Shanghai')!;
        expect(readTimeClues(db, future).clues).toHaveLength(1);
        db.deleteMessage(message.id);
        expect(readTimeClues(db, future).clues).toEqual([]);
    });
    it('ignored clues leave the list and the unread count; editing the source brings them back', () => {
        const { message } = add('2026-09-14 15:00 检查。2026-09-14 16:00 复盘。');
        const [first, second] = readTimeClues(db, range).clues;
        expect(ignoreTimeClue(db, first.id)).toBe(true);
        expect(ignoreTimeClue(db, 'missing')).toBe(false);
        expect(readTimeClues(db, range)).toMatchObject({ unread: 1, clues: [expect.objectContaining({ id: second.id })] });
        expect(readTimeClues(db, range, message.threadId).clues).toHaveLength(1);
        db.updateMessageContent(message.id, { id: 'updated', role: 'user', parts: [{ type: 'text', text: '2026-09-14 15:00 检查。' }] });
        expect(readTimeClues(db, range).clues).toHaveLength(1);
    });
    it('excludes assistants, automated jobs, incognito and abandoned branches', () => {
        add('2026-09-14 助手声称完成。', 'assistant');
        add('2026-09-14 自动注入。', 'user', { source: 'cron' });
        const { thread } = add('2026-09-14 来源。');
        db.updateThread(thread.id, { metadata: { activePath: [] } });
        expect(readTimeClues(db, range).clues).toEqual([]);
        const hidden = add('2026-09-14 私密。');
        db.updateThread(hidden.thread.id, { isIncognito: true });
        expect(readTimeClues(db, range).clues).toEqual([]);
    });
    it('does not mark arrivals after a displayed-page snapshot seen, or fabricate IDs', () => {
        add('2026-09-14 A。');
        const snapshot = readTimeClues(db, range);
        add('2026-09-14 B。');
        acknowledgeTimeClues(db, range.startDate, [...snapshot.clues.map(clue => clue.id), 'fake']);
        expect(readTimeClues(db, range).unread).toBe(1);
        expect(db.getSqlite()!.prepare('SELECT COUNT(*) AS count FROM time_clue_seen').get()).toEqual({ count: 1 });
    });
    it('marks today seen from any range that contains today (today → seen → this week → seen)', () => {
        vi.setSystemTime(new Date('2026-09-15T04:00:00Z'));
        const today = parseDateRangeId('2026-09-15..2026-09-16~Asia/Shanghai')!;
        const week = parseDateRangeId('2026-09-14..2026-09-21~Asia/Shanghai')!;
        add('2026-09-15 今天。2026-09-14 昨天。2026-09-16 明天。');
        acknowledgeTimeClues(
            db,
            today.startDate,
            readTimeClues(db, today).clues.map(clue => clue.id)
        );
        expect(readTimeClues(db, today).unread).toBe(0);
        const weekView = readTimeClues(db, week);
        expect(weekView.unread).toBe(0);
        expect(weekView.clues.find(clue => clue.date === '2026-09-15')?.seen).toBe(true);
        add('2026-09-15 又一条。');
        const weekAgain = readTimeClues(db, week);
        expect(weekAgain.unread).toBe(1);
        acknowledgeTimeClues(
            db,
            today.startDate,
            weekAgain.clues.filter(clue => clue.date === '2026-09-15').map(clue => clue.id)
        );
        expect(readTimeClues(db, week).unread).toBe(0);
        expect(
            readTimeClues(db, week)
                .clues.filter(clue => clue.date === '2026-09-15')
                .every(clue => clue.seen)
        ).toBe(true);
        expect(readTimeClues(db, today).unread).toBe(0);
    });
    it('surfaces a date span on every covered day and lets each covered day be marked seen', () => {
        add('计划于2026年10月12日至2026年10月14日进行施工。');
        const middle = parseDateRangeId('2026-10-13..2026-10-14~Asia/Shanghai')!;
        const after = parseDateRangeId('2026-10-15..2026-10-16~Asia/Shanghai')!;
        expect(readTimeClues(db, middle).clues).toMatchObject([{ date: '2026-10-12', endDate: '2026-10-14' }]);
        expect(readTimeClues(db, after).clues).toEqual([]);
        vi.setSystemTime(new Date('2026-10-13T04:00:00Z'));
        const view = readTimeClues(db, middle);
        expect(view.unread).toBe(1);
        acknowledgeTimeClues(db, '2026-10-13', [view.clues[0].id]);
        expect(readTimeClues(db, middle)).toMatchObject({ unread: 0, clues: [{ seen: true }] });
    });
    it('cleans index rows and seen receipts when the source thread is deleted', () => {
        const { thread } = add('2026-09-14 核查。');
        acknowledgeTimeClues(
            db,
            range.startDate,
            readTimeClues(db, range).clues.map(clue => clue.id)
        );
        db.deleteThread(thread.id);
        expect(readTimeClues(db, range).clues).toEqual([]);
        expect(db.getSqlite()!.prepare('SELECT COUNT(*) AS count FROM time_clue_seen').get()).toEqual({ count: 0 });
        expect(db.getSqlite()!.prepare('SELECT COUNT(*) AS count FROM message_time_clues').get()).toEqual({ count: 0 });
    });
    it('pages dense matches with an explicit partial-history boundary and no reminders', () => {
        add('2026-09-14 同日。'.repeat(60));
        const first = readTimeClues(db, range);
        const second = readTimeClues(db, range, undefined, first.nextOffset!);
        expect(first).toMatchObject({ hasMore: true, nextOffset: 50, allHistoryIndexed: false });
        expect(first.clues).toHaveLength(50);
        expect(second.clues).toHaveLength(10);
        expect(new Set([...first.clues, ...second.clues].map(clue => clue.id)).size).toBe(60);
        const tomorrow = parseDateRangeId('2026-09-15..2026-09-16~Asia/Shanghai')!;
        expect(readTimeClues(db, tomorrow).clues).toEqual([]);
        expect(readTimeClues(db, tomorrow).allHistoryIndexed).toBe(false);
    });
    it('reads a new message with the tool model once, shares concurrent readings, and re-reads only an edit', async () => {
        const calls: string[] = [];
        setTimeClueTextGenerator(async (_system, prompt) => {
            calls.push(prompt);
            return '[{"expression":"周一","date":"2026-09-21"}]';
        });
        const { message, thread } = add('周一 review', 'user', { sentAtTimeZone: 'Asia/Shanghai' });
        // addMessage started one reading; the server's own call joins it.
        const [first, second] = await Promise.all([indexMessageTimeClues(db, message.id), indexMessageTimeClues(db, message.id)]);
        expect(first).toEqual({ count: 1, hasMore: false, parser: 'model' });
        expect(second).toBe(first);
        expect(calls).toHaveLength(1);
        const week = parseDateRangeId('2026-09-14..2026-09-22~Asia/Shanghai')!;
        expect(readTimeClues(db, week, thread.id).clues).toMatchObject([{ expression: '周一', date: '2026-09-21', offset: 0 }]);
        expect(await indexMessageTimeClues(db, message.id)).toEqual({ count: 1, hasMore: false, parser: 'model' });
        expect(calls).toHaveLength(1);
        db.updateMessageContent(message.id, { id: message.id, role: 'user', parts: [{ type: 'text', text: '改到周一下午' }] });
        expect(readTimeClues(db, week, thread.id).clues).toEqual([]);
        await indexMessageTimeClues(db, message.id);
        expect(calls).toHaveLength(2);
        expect(readTimeClues(db, week, thread.id).clues).toMatchObject([{ expression: '周一', offset: 2 }]);
    });
    it('falls back to the grammar when the model has no answer, and drops a reading of a message edited meanwhile', async () => {
        let release: (value: string | null) => void = () => {};
        setTimeClueTextGenerator(() => new Promise(resolve => (release = resolve)));
        const { message, thread } = add('明天三点 和 周一', 'user', { sentAtTimeZone: 'Asia/Shanghai' });
        const reading = indexMessageTimeClues(db, message.id);
        db.updateMessageContent(message.id, { id: message.id, role: 'user', parts: [{ type: 'text', text: '改天再说' }] });
        const answers = ['[]'];
        setTimeClueTextGenerator(async () => answers.shift() ?? null);
        release('[{"expression":"周一","date":"2026-09-21"}]');
        // The stale reading is dropped and the edit read in its place.
        expect(await reading).toEqual({ count: 0, hasMore: false, parser: 'model' });
        const week = parseDateRangeId('2026-09-14..2026-09-22~Asia/Shanghai')!;
        expect(readTimeClues(db, week, thread.id).clues).toEqual([]);
        expect(answers).toEqual([]);
        setTimeClueTextGenerator(async () => null);
        const plain = add('明天三点 和 周一', 'user', { sentAtTimeZone: 'Asia/Shanghai' });
        expect(await indexMessageTimeClues(db, plain.message.id)).toEqual({ count: 1, hasMore: false, parser: 'grammar' });
        expect(readTimeClues(db, week, plain.thread.id).clues).toMatchObject([{ expression: '明天三点', date: '2026-09-15', time: '03:00' }]);
    });
});
