import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { DatabaseService } from '../database-sqlite';
import { indexTemporalMessage, temporalDateSources, type TemporalFact } from './temporalIndex';
import { parseDateRangeId } from '../../shared/lib/references/dateRange';

let db: DatabaseService;
beforeEach(async () => {
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = join(mkdtempSync(join(tmpdir(), 'alma-temporal-etest-')), 'test.db');
    await db.initialize();
});
afterEach(() => db.close());
const week = parseDateRangeId('2026-09-07..2026-09-14~Asia/Shanghai')!;
const fact = (quote: string, fields: Partial<TemporalFact> = {}): TemporalFact => ({
    title: '工作记录',
    quote,
    state: 'completed',
    eventDate: null,
    dueDate: null,
    completedDate: '2026-09-09',
    ...fields,
});
const add = (text: string) => {
    const thread = db.createThread('TIME-CROSS-02');
    db.addMessage(thread.id, { id: `source-${thread.id}`, role: 'user', parts: [{ type: 'text', text }] }, { appendToActivePath: true });
    return thread;
};
describe('semantic time index against native SQLite original messages', () => {
    it('keeps old imports out of this week and counts work started last week completed this week', async () => {
        const text = '补录：9月2日完成旧报告。9月3日启动核验，9月9日完成核验。承诺9月12日交付，但尚未确认。';
        const thread = add(text);
        const entries = [
            fact('9月2日完成旧报告。', { completedDate: '2026-09-02' }),
            fact('9月3日启动核验，9月9日完成核验。', { eventDate: '2026-09-03' }),
            fact('承诺9月12日交付，但尚未确认。', { state: 'unconfirmed', completedDate: null, dueDate: '2026-09-12' }),
        ];
        await indexTemporalMessage(db, async () => JSON.stringify(entries), thread.id, 0, 0);
        const result = temporalDateSources(db, week);
        expect(result.facts).toHaveLength(2);
        expect(result.facts.map(item => item.state).sort()).toEqual(['completed', 'unconfirmed']);
        expect(result.facts.every(item => item.sourceUri.includes(thread.id))).toBe(true);
        expect(result.allHistoryIndexed).toBe(false);
    });
    it('reuses a verified receipt without another model call and invalidates on source edit', async () => {
        const thread = add('9月9日完成核验。');
        const generate = vi.fn(async () => JSON.stringify([fact('9月9日完成核验。')]));
        await indexTemporalMessage(db, generate, thread.id, 0, 0);
        expect((await indexTemporalMessage(db, generate, thread.id, 0, 0)).cached).toBe(true);
        expect(generate).toHaveBeenCalledTimes(1);
        db.getSqlite()!
            .prepare('UPDATE chat_messages SET message = ? WHERE thread_id = ?')
            .run(JSON.stringify({ role: 'user', parts: [{ type: 'text', text: '旧状态不再成立' }] }), thread.id);
        expect(temporalDateSources(db, week).facts).toEqual([]);
    });
    it('rejects fabricated quotes and planned completion dates without saving anything', async () => {
        const thread = add('承诺9月12日交付，尚未确认。');
        await expect(indexTemporalMessage(db, async () => JSON.stringify([fact('不存在的完成记录')]), thread.id, 0, 0)).rejects.toThrow('original source');
        await expect(
            indexTemporalMessage(db, async () => JSON.stringify([fact('承诺9月12日交付，尚未确认。', { state: 'planned' })]), thread.id, 0, 0)
        ).rejects.toThrow();
        expect(temporalDateSources(db, week).facts).toEqual([]);
    });
    it('pages long ORIGINAL text through the tail without falsely claiming full coverage', async () => {
        const thread = add('测试说明。'.repeat(4000) + '\n9月9日完成核验。');
        const generate = vi.fn(async (_system, prompt) => {
            const source = JSON.parse(prompt).originalText;
            return JSON.stringify(source.includes('9月9日完成核验。') ? [fact('9月9日完成核验。')] : []);
        });
        let chunk = 0;
        for (;;) {
            const result = await indexTemporalMessage(db, generate, thread.id, 0, chunk);
            if (result.nextChunkOffset === null) break;
            expect(result.nextOffset).toBe(0);
            chunk = result.nextChunkOffset;
        }
        expect(generate.mock.calls.length).toBeGreaterThan(1);
        expect(temporalDateSources(db, week).facts).toHaveLength(1);
    });
    it('cannot publish a result if the selected branch changes while the model runs', async () => {
        const thread = add('9月9日完成核验。');
        await expect(
            indexTemporalMessage(
                db,
                async () => {
                    db.updateThread(thread.id, { metadata: { activePath: [] } });
                    return JSON.stringify([fact('9月9日完成核验。')]);
                },
                thread.id,
                0,
                0
            )
        ).rejects.toThrow('Source changed');
        expect(temporalDateSources(db, week).facts).toEqual([]);
    });
    it('does not index an assistant claim and removes deleted source facts', async () => {
        const thread = add('9月9日完成核验。');
        db.addMessage(thread.id, { id: 'assistant', role: 'assistant', parts: [{ type: 'text', text: 'everything completed' }] }, { appendToActivePath: true });
        const generate = vi.fn(async () => JSON.stringify([fact('9月9日完成核验。')]));
        expect(await indexTemporalMessage(db, generate, thread.id, 1, 0)).toMatchObject({ skipped: true });
        expect(generate).not.toHaveBeenCalled();
        await indexTemporalMessage(db, generate, thread.id, 0, 0);
        db.getSqlite()!.prepare('DELETE FROM chat_messages WHERE thread_id = ?').run(thread.id);
        expect(temporalDateSources(db, week).facts).toEqual([]);
    });
});
