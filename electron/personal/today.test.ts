import { describe, expect, it } from 'vitest';
import { buildToday, enrichToday, firstLine, parseTodayRange, todayMessageOf } from './today';
import type { Approval, BackgroundRun } from './personalAgent';

const now = new Date('2026-11-25T12:00:00.000Z');

describe('personal today', () => {
    it('takes a summary line off markdown, clipped at the end', () => {
        expect(firstLine('## Morning brief\n\n- **3 PRs** need review')).toBe('Morning brief');
        expect(firstLine('\n\n---\n> [Report](https://x.y) is ready: see `out.pdf`\nmore')).toBe('Report is ready: see out.pdf');
        expect(firstLine('| a | b |\n|---|---|')).toBe('a | b');
        expect(firstLine('```\n```')).toBe('');
        expect(firstLine('abcdefghij', 5)).toBe('abcd…');
    });

    it('reads a day in the client zone', () => {
        const at = new Date('2026-11-25T03:00:00.000Z');
        const today = parseTodayRange(undefined, 1, 480, at)!;
        expect([today.from.toISOString(), today.to.toISOString()]).toEqual(['2026-11-24T16:00:00.000Z', '2026-11-25T16:00:00.000Z']);
        const earlier = parseTodayRange('2026-11-23', 7, 480, at)!;
        expect([earlier.from.toISOString(), earlier.to.toISOString()]).toEqual(['2026-11-16T16:00:00.000Z', '2026-11-23T16:00:00.000Z']);
        expect(parseTodayRange('nope', 1, 0, at)).toBeNull();
    });

    it('sorts runs into attention, output and quiet', () => {
        const run = (r: Partial<BackgroundRun>): BackgroundRun => ({ kind: 'routine', source: 'cron', costUsd: 0, title: r.id!, ...r }) as BackgroundRun;
        const runs = [
            run({ id: 'old', status: 'done', startedAt: '2026-11-24T08:00:00.000Z', completedAt: '2026-11-24T08:01:00.000Z', summary: 'old news' }),
            run({ id: 'brief', status: 'done', startedAt: '2026-11-25T08:00:00.000Z', completedAt: '2026-11-25T08:02:00.000Z', summary: '## Brief\nThree PRs', reportMessageId: 'm1' }),
            run({ id: 'hb', status: 'done', startedAt: '2026-11-25T09:00:00.000Z', completedAt: '2026-11-25T09:00:10.000Z', summary: 'HEARTBEAT_OK' }),
            run({ id: 'fail', kind: 'dispatch', status: 'failed', startedAt: '2026-11-25T10:10:00.000Z', completedAt: '2026-11-25T10:20:00.000Z', error: 'wrangler: 401\nstack' }),
            run({ id: 'wait', kind: 'dispatch', title: 'Pay invoice', status: 'waiting', startedAt: '2026-11-25T10:30:00.000Z' }),
            run({ id: 'live', status: 'running', startedAt: '2026-11-25T11:50:00.000Z' }),
        ];
        const aps = [
            { id: 'a1', runId: 'wait', threadId: 't9', category: 'spend', action: 'pay', summary: 'Pay $40', status: 'pending', createdAt: '2026-11-25T10:31:00.000Z', messageId: 'm9' },
        ] as Approval[];
        const rg = parseTodayRange(undefined, 1, 0, now)!;
        const res = buildToday(runs, aps, rg);
        expect(res.attention.map(r => r.id)).toEqual(['approval:a1', 'fail']);
        expect(res.attention[0]).toMatchObject({ title: 'Pay invoice', summary: 'Pay $40', messageId: 'm9' });
        expect(res.attention[1].summary).toBe('wrangler: 401');
        // its heading only repeats the title ('brief'): the line after it is the summary
        expect(res.items.map(r => [r.id, r.summary])).toEqual([['brief', 'Three PRs']]);
        expect(res.quiet.map(r => r.id)).toEqual(['hb']);
        expect(res.running).toBe(1);
        const y = buildToday(runs, aps, parseTodayRange('2026-11-24', 1, 0, now)!);
        expect([y.attention.length, y.items.map(r => r.id), y.running]).toEqual([0, ['old'], 0]);
    });

    it('points rows at the main conversation and its files', () => {
        const m = (id: string, role: string, text: string, files: unknown[], at: string) =>
            todayMessageOf({ id, createdAt: at, message: JSON.stringify({ role, parts: text ? [{ type: 'text', text }] : [] }), metadata: { endResources: files } });
        const msgs = [
            m('r1', 'assistant', 'Brief: three PRs', [], '2026-11-25T08:01:30.000Z'),
            m('m1', 'assistant', 'Clips done', [], '2026-11-25T11:30:01.000Z'),
            m('f1', 'assistant', '', [{ type: 'file', path: '/x/01.mp4', title: '01.mp4' }], '2026-11-25T11:30:02.000Z'),
            m('m2', 'assistant', 'Pushed', [{ path: '/x/03.mp4' }], '2026-11-25T11:31:00.000Z'),
        ];
        const rg = parseTodayRange(undefined, 1, 0, now)!;
        const res = buildToday(
            [
                { id: 'brief', kind: 'routine', title: 'Brief', status: 'done', threadId: 'main', source: 'cron', costUsd: 0, startedAt: '2026-11-25T08:00:00.000Z', completedAt: '2026-11-25T08:01:20.000Z', summary: 'Brief: three PRs' },
                { id: 'h', kind: 'dispatch', title: 'herdr', status: 'done', source: 'x', costUsd: 0, startedAt: '2026-11-25T11:00:00.000Z', completedAt: '2026-11-25T11:30:00.000Z', summary: 'Clips done', reportMessageId: 'm1' },
            ],
            [],
            rg
        );
        enrichToday(msgs, 'main', res);
        expect(res.items[0]).toMatchObject({ id: 'h', threadId: 'main', files: [{ path: '/x/01.mp4', title: '01.mp4' }] });
        expect(res.items[1]).toMatchObject({ id: 'brief', messageId: 'r1', threadId: 'main' });
        expect(res.items[1].files).toBeUndefined();
    });
});
