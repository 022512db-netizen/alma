/**
 * G168: the golden for repeatedReply (replyTarget.ts) and the two rules it
 * leans on (shared/lib/duplicateReply.ts isNearDuplicateReply,
 * shared/lib/noOutputReply.ts isNoOutputSentinel), which Go answers in
 * server-go/internal/cronops/repeat.go. Node's answers are written to
 * server-go/internal/cronops/testdata/g168_repeat.json; the Go test
 * (TestG168RepeatGolden) must give the same ones. `G168_GOLDEN_UPDATE=1`
 * rewrites the file; otherwise Node's answers must equal it.
 */
import fs from 'fs';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { isNearDuplicateReply } from '../../shared/lib/duplicateReply';
import { isNoOutputSentinel } from '../../shared/lib/noOutputReply';
import { repeatedReply, type PathRow } from './replyTarget';

const GOLDEN = path.join(__dirname, '..', '..', 'server-go', 'internal', 'cronops', 'testdata', 'g168_repeat.json');

const SENTINELS = [
    '(no output)',
    '（无输出）',
    '**(No Output)**',
    '"no output".',
    'NO OUTPUT',
    'nothing to report。',
    '「出力なし」',
    '(no output京)',
    '(no output dying)',
    '(no output from the linter is expected here)',
    '我先清理空间，再让它继续干活。 (no output)',
    '我先清理空间 （没有输出）。',
    'ran it twice, the second time no output',
    '　(no output) ',
    '( no output )',
    '(no outputs)',
    '',
    '   ',
    'no output at all',
    '(nothing to report)\n',
    '（無輸出）',
    '(no output\n)',
];

const PAIRS: [string, string][] = [
    ['好的', '好的'],
    ['I have finished the migration and pushed it to main.', 'I have finished the migration and pushed it to main!'],
    ['I have finished the migration and pushed it to main.', 'Done: the migration is finished and pushed to main.'],
    ['我已经把迁移做完了，并且推到了 main 分支。', '迁移已经做完了，并且推到了 main 分支。'],
    ['我已经把迁移做完了，并且推到了 main 分支。', '我已经把迁移做完了，并且推到了 main 分支。另外我还顺手修好了三个测试，更新了文档，补上了发布说明，然后又检查了一遍线上版本。'],
    ['The build is green on all four platforms now.', 'THE BUILD IS GREEN ON ALL FOUR PLATFORMS NOW 🎉'],
    ['Ünïcödé façade résumé naïve', 'unicode facade resume naive'],
    ['Straße Straße Straße', 'STRASSE STRASSE STRASSE'],
    ['İstanbul is the largest city', 'istanbul is the largest city'],
    ['1234567890 1234567890', '1234567890-1234567890'],
    ['short', 'short'],
    ['the quick brown fox jumps over the lazy dog', 'the lazy dog jumps over the quick brown fox'],
    ['abcabcabcabcabcabc', 'abcabcabcabcabcabcabcabcabcabcabcabcabcabcabcabcabcabcabcabc'],
    ['', 'something long enough to count here'],
];

function row(id: string, role: string, text: string | null, createdAt: string | null, metadata?: object, extraParts?: unknown[]): PathRow {
    const parts: unknown[] = text === null ? [] : [{ type: 'text', text }];
    return { id, message: { role, parts: [...parts, ...(extraParts ?? [])] }, metadata, createdAt };
}

const T0 = '2026-03-01T10:00:00.000Z';
const T1 = '2026-03-01T10:01:00.000Z';
const T11 = '2026-03-01T10:11:00.001Z';
const ANSWER = 'I have finished the migration and pushed it to main.';

const PATHS: { name: string; path: PathRow[]; id: string }[] = [
    { name: 'repeat', id: 'a2', path: [row('u1', 'user', 'do it', T0), row('a1', 'assistant', ANSWER, T0), row('a2', 'assistant', ANSWER + '!', T1)] },
    { name: 'user between', id: 'a2', path: [row('a1', 'assistant', ANSWER, T0), row('u1', 'user', 'thanks', T0), row('a2', 'assistant', ANSWER, T1)] },
    {
        name: 'nudge between',
        id: 'a2',
        path: [row('a1', 'assistant', ANSWER, T0), row('n1', 'user', '[System] keep your promise', T0, { personalNudge: true }), row('a2', 'assistant', ANSWER, T1)],
    },
    {
        name: 'nudged no output',
        id: 'a2',
        path: [row('a1', 'assistant', ANSWER, T0), row('n1', 'user', 'go on', T0, { personalNudge: true }), row('a2', 'assistant', '（无输出）', T1)],
    },
    { name: 'no output, no nudge', id: 'a2', path: [row('a1', 'assistant', ANSWER, T0), row('a2', 'assistant', '(no output)', T1)] },
    { name: 'too far apart', id: 'a2', path: [row('a1', 'assistant', ANSWER, T0), row('a2', 'assistant', ANSWER, T11)] },
    { name: 'no times', id: 'a2', path: [row('a1', 'assistant', ANSWER, null), row('a2', 'assistant', ANSWER, null)] },
    {
        name: 'unseen rows skipped',
        id: 'a3',
        path: [
            row('a1', 'assistant', ANSWER, T0),
            row('c1', 'assistant', 'summary of the conversation so far', T0, { isCompactionSummary: true }),
            row('d1', 'assistant', 'another reply entirely different', T0, { personalDuplicateOf: 'x' }),
            row('p1', 'assistant', '(no output)', T0, { personal: { type: 'notification' } }),
            row('t1', 'assistant', null, T0, undefined, [{ type: 'tool-bash', state: 'output-available' }]),
            row('a3', 'assistant', ANSWER, T1),
        ],
    },
    { name: 'different', id: 'a2', path: [row('a1', 'assistant', ANSWER, T0), row('a2', 'assistant', 'Something else entirely, about the weather today.', T1)] },
    { name: 'user row asked', id: 'u1', path: [row('a1', 'assistant', ANSWER, T0), row('u1', 'user', ANSWER, T1)] },
    { name: 'missing', id: 'zz', path: [row('a1', 'assistant', ANSWER, T0)] },
    { name: 'empty text', id: 'a2', path: [row('a1', 'assistant', ANSWER, T0), row('a2', 'assistant', '  ', T1)] },
    { name: 'first', id: 'a1', path: [row('a1', 'assistant', ANSWER, T0)] },
    {
        name: 'system turn is no request',
        id: 'a2',
        path: [row('a1', 'assistant', ANSWER, T0), row('s1', 'user', '[System Event - CronJob] tick', T0), row('a2', 'assistant', ANSWER, T1)],
    },
    {
        name: 'image-only user is a request',
        id: 'a2',
        path: [row('a1', 'assistant', ANSWER, T0), row('u1', 'user', null, T0, undefined, [{ type: 'file', url: 'x' }]), row('a2', 'assistant', ANSWER, T1)],
    },
];

describe('G168 repeatedReply golden', () => {
    it('matches the Go golden', () => {
        const got =
            JSON.stringify(
                {
                    sentinels: SENTINELS.map(text => ({ text, out: isNoOutputSentinel(text) })),
                    pairs: PAIRS.map(([earlier, later]) => ({ earlier, later, out: isNearDuplicateReply(earlier, later) })),
                    paths: PATHS.map(p => ({ name: p.name, id: p.id, path: p.path, out: repeatedReply(p.path, p.id) })),
                },
                null,
                2
            ) + '\n';
        if (process.env.G168_GOLDEN_UPDATE === '1') {
            fs.mkdirSync(path.dirname(GOLDEN), { recursive: true });
            fs.writeFileSync(GOLDEN, got);
        }
        expect(got).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
