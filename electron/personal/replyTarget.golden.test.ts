/**
 * G169: the golden for pickReplyTarget and latestUserText (replyTarget.ts),
 * which Go answers in server-go/internal/cronops/reply.go
 * (PickReplyTargetTo, LatestUserText). Node's answers are written to
 * server-go/internal/cronops/testdata/g169_reply_target.json; the Go test
 * (TestG169ReplyTargetGolden) must give the same ones.
 * `G169_GOLDEN_UPDATE=1` rewrites the file; otherwise Node's answers must
 * equal it.
 */
import fs from 'fs';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { latestUserText, pickReplyTarget, type PathRow, type ReplyTargetOptions } from './replyTarget';

const GOLDEN = path.join(__dirname, '..', '..', 'server-go', 'internal', 'cronops', 'testdata', 'g169_reply_target.json');

function row(id: string, role: string, text: string | null, metadata?: object, extraParts?: unknown[]): PathRow {
    const parts: unknown[] = text === null ? [] : [{ type: 'text', text }];
    return { id, message: { role, parts: [...parts, ...(extraParts ?? [])] }, metadata, createdAt: '2026-03-01T10:00:00.000Z' };
}

const LONG = 'Please look at the login page. '.repeat(20) + '**bold** `code` <quote>old</quote> @[Ann](alma://user/1) done';

const PATHS: Record<string, PathRow[]> = {
    plain: [row('u1', 'user', 'first ask'), row('a1', 'assistant', 'answer one'), row('u2', 'user', 'second ask'), row('a2', 'assistant', 'answer two')],
    tail: [row('u1', 'user', 'first ask'), row('a1', 'assistant', 'answer one'), row('u2', 'user', LONG)],
    apart: [
        row('u1', 'user', 'main ask'),
        row('u2', 'user', 'side question', { personalBusy: true }),
        row('u3', 'user', 'dispatched job', { personalDispatch: 'run-1' }),
        row('a1', 'assistant', 'answer'),
    ],
    system: [
        row('u1', 'user', 'real ask'),
        row('n1', 'user', 'keep going', { personalNudge: true }),
        row('s1', 'user', '[System Event - CronJob] tick'),
        row('s2', 'user', '[The user approved request 7] go'),
        row('r1', 'user', 'run prompt', { personalRunId: 'r' }),
        row('p1', 'user', 'approval', { personalApprovalId: 'p' }),
        row('a1', 'assistant', 'answer'),
    ],
    image: [row('u1', 'user', 'words first'), row('u2', 'user', null, undefined, [{ type: 'file', url: 'x' }]), row('a1', 'assistant', 'answer')],
    optimistic: [row('optimistic-1', 'user', 'pending'), row('a1', 'assistant', 'answer')],
    empty: [],
    assistantOnly: [row('a1', 'assistant', 'hello'), row('a2', 'assistant', 'again')],
};

const OPTS: ReplyTargetOptions[] = [
    {},
    { always: true },
    { before: 'a2' },
    { before: 'a2', always: true },
    { before: 'a1' },
    { before: 'a1', always: true },
    { before: 'u2', always: true },
    { before: 'missing', always: true },
    { to: 'u1' },
    { to: 'u1', always: true },
    { to: 'u2', always: true },
    { to: 'a1', always: true },
    { to: 'missing', always: true },
    { to: 'u2', before: 'u2', always: true },
    { to: 'u1', before: 'a1' },
    { to: 'u1', before: 'a1', always: true },
    { to: 'n1', always: true },
    { to: 'u2', before: 'missing', always: true },
];

describe('G169 replyTarget golden', () => {
    it('matches the Go golden', () => {
        const got =
            JSON.stringify(
                {
                    targets: Object.entries(PATHS).flatMap(([name, p]) =>
                        OPTS.map(opts => ({ name, path: p, opts, out: pickReplyTarget(p, 'thread-1', opts) }))
                    ),
                    latest: Object.entries(PATHS).map(([name, p]) => ({ name, path: p, out: latestUserText(p) })),
                },
                null,
                2
            ) + '\n';
        if (process.env.G169_GOLDEN_UPDATE === '1') {
            fs.mkdirSync(path.dirname(GOLDEN), { recursive: true });
            fs.writeFileSync(GOLDEN, got);
        }
        expect(got).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
