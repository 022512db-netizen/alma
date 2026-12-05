import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { DatabaseService } from '../database-sqlite';
import { acknowledgeTimeClues, ignoreTimeClue, readTimeClues } from './timeClues';
import { forgetAllTeamClues, forgetTeamMessageClues, indexTeamMentionClues, teamPostCluesCurrent } from './teamTimeClues';
import { setTimeClueTextGenerator } from './timeClueModel';
import { parseDateRangeId } from '../../shared/lib/references/dateRange';

let db: DatabaseService;
const range = parseDateRangeId('2026-09-14..2026-09-16~Asia/Shanghai')!;
const me = { name: 'Been Test Member' };
const post = (id: string, text: string, extra: Record<string, unknown> = {}) => ({
    id,
    threadId: 'channel-1',
    role: 'user',
    parts: [{ type: 'text', text }],
    timestamp: '2026-09-14T06:00:00Z',
    metadata: { source: 'team', teamAuthor: { memberId: 'organizer', name: 'Tester' }, sentAtTimeZone: 'Asia/Shanghai', slotId: id, ...extra },
});
beforeEach(async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-09-14T04:00:00Z'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = join(mkdtempSync(join(tmpdir(), 'alma-team-clues-')), 'test.db');
    await db.initialize();
});
afterEach(() => {
    setTimeClueTextGenerator(null);
    db.close();
    vi.useRealTimers();
});

describe('team mention clues on a member machine', () => {
    it('indexes a post that @-addresses me and lists it with the ordinary clues', async () => {
        expect(await indexTeamMentionClues(db, post('p1', '@Been Test Member 明天下午三点交稿'), me, '#general')).toEqual({
            count: 1,
            hasMore: false,
            parser: 'grammar',
        });
        const result = readTimeClues(db, range);
        expect(result.clues).toHaveLength(1);
        expect(result.clues[0]).toMatchObject({
            date: '2026-09-15',
            time: '15:00',
            threadTitle: '#general',
            originalTimeZone: 'Asia/Shanghai',
            seen: false,
            team: { threadId: 'channel-1', slotId: 'p1', channelTitle: '#general', author: 'Tester' },
        });
        expect(result.unread).toBe(0); // due tomorrow, not today
        await indexTeamMentionClues(db, post('p2', '@Been Test Member 今天 15:00 站会'), me, '#general');
        expect(readTimeClues(db, range).unread).toBe(1);
    });
    it('ignores posts addressed to someone else, to a longer name, or written by Alma', async () => {
        expect((await indexTeamMentionClues(db, post('p1', '@Tester 明天三点'), me, '#general')).count).toBe(0);
        expect((await indexTeamMentionClues(db, post('p2', '@Been Test Members 明天三点'), me, '#general')).count).toBe(0);
        expect((await indexTeamMentionClues(db, { ...post('p3', '@Been Test Member 明天三点'), role: 'assistant' }, me, '#general')).count).toBe(0);
        expect((await indexTeamMentionClues(db, post('p4', 'Been Test Member 明天三点'), me, '#general')).count).toBe(0);
        expect(readTimeClues(db, range).clues).toEqual([]);
    });
    it('shares receipts and ignore with the ordinary ledger; a re-delivery keeps them', async () => {
        await indexTeamMentionClues(db, post('p1', '@Been Test Member 今天下午三点核查，2026-09-15 复盘'), me, '#general');
        const [today, tomorrow] = readTimeClues(db, range).clues;
        expect(readTimeClues(db, range).unread).toBe(1);
        acknowledgeTimeClues(db, range.startDate, [today.id]);
        expect(readTimeClues(db, range).unread).toBe(0);
        expect(readTimeClues(db, range).clues[0].seen).toBe(true);
        expect(ignoreTimeClue(db, tomorrow.id)).toBe(true);
        await indexTeamMentionClues(db, post('p1', '@Been Test Member 今天下午三点核查，2026-09-15 复盘'), me, '#general');
        expect(readTimeClues(db, range).clues.map(c => c.id)).toEqual([today.id]);
        expect(readTimeClues(db, range).clues[0].seen).toBe(true);
    });
    it('an edit that drops the mention, a deletion, or leaving the team removes the rows', async () => {
        await indexTeamMentionClues(db, post('p1', '@Been Test Member 今天三点'), me, '#general');
        await indexTeamMentionClues(db, post('p2', '@Been Test Member 今天四点'), me, '#general');
        expect(readTimeClues(db, range).clues).toHaveLength(2);
        await indexTeamMentionClues(db, post('p1', '@Tester 今天三点'), me, '#general');
        expect(readTimeClues(db, range).clues).toHaveLength(1);
        forgetTeamMessageClues(db, 'p2');
        expect(readTimeClues(db, range).clues).toHaveLength(0);
        await indexTeamMentionClues(db, post('p3', '@Been Test Member 今天五点'), me, '#general');
        forgetAllTeamClues(db);
        expect(readTimeClues(db, range).clues).toHaveLength(0);
    });
    it('a renamed channel is reflected; a post without a zone keeps only absolute dates', async () => {
        await indexTeamMentionClues(db, post('p1', '@Been Test Member 明天三点 和 2026-09-14 复盘', { sentAtTimeZone: undefined }), me, '#general');
        expect(readTimeClues(db, range).clues.map(c => c.date)).toEqual(['2026-09-14']);
        await indexTeamMentionClues(db, post('p1', '@Been Test Member 明天三点 和 2026-09-14 复盘', { sentAtTimeZone: undefined }), me, '#ops');
        expect(readTimeClues(db, range).clues[0].threadTitle).toBe('#ops');
    });
    it('reads an addressed post with the tool model once per version, grammar when the model fails, and never for a re-delivery', async () => {
        const calls: string[] = [];
        setTimeClueTextGenerator(async (_system, prompt) => {
            calls.push(prompt);
            if (calls.length === 1) return '[{"expression":"大后天","date":"2026-09-17"},{"expression":"周一上午十点","date":"2026-09-21","time":"10:00"}]';
            return 'sorry';
        });
        const p1 = post('p1', '@Been Test Member 大后天出差，周一上午十点评审');
        expect(await indexTeamMentionClues(db, p1, me, '#general')).toEqual({ count: 2, hasMore: false, parser: 'model' });
        expect(calls).toHaveLength(1);
        expect(JSON.parse(calls[0])).toMatchObject({ text: '@Been Test Member 大后天出差，周一上午十点评审', timeZoneKnown: true });
        expect(JSON.parse(calls[0]).anchor).toContain('2026-09-14 14:00 (Monday), time zone Asia/Shanghai');
        const week = parseDateRangeId('2026-09-14..2026-09-22~Asia/Shanghai')!;
        expect(readTimeClues(db, week).clues.map(c => [c.expression, c.date, c.time])).toEqual([
            ['大后天', '2026-09-17', null],
            ['周一上午十点', '2026-09-21', '10:00'],
        ]);
        expect(teamPostCluesCurrent(db, p1, me)).toBe(true);
        expect(await indexTeamMentionClues(db, p1, me, '#general')).toEqual({ count: 2, hasMore: false, parser: 'model' });
        expect(calls).toHaveLength(1);
        // An edited post is read again; an unusable answer falls back to the grammar.
        expect(await indexTeamMentionClues(db, post('p1', '@Been Test Member 明天三点'), me, '#general')).toEqual({
            count: 1,
            hasMore: false,
            parser: 'grammar',
        });
        expect(calls).toHaveLength(2);
        expect(readTimeClues(db, week).clues.map(c => c.expression)).toEqual(['明天三点']);
        // Someone else's post costs no call at all.
        expect(await indexTeamMentionClues(db, post('p2', '@Tester 明天三点'), me, '#general')).toMatchObject({ count: 0 });
        expect(calls).toHaveLength(2);
        // Two deliveries in flight share one reading.
        const p3 = post('p3', '@Been Test Member 后天');
        await Promise.all([indexTeamMentionClues(db, p3, me, '#general'), indexTeamMentionClues(db, p3, me, '#general')]);
        expect(calls).toHaveLength(3);
    });
});
