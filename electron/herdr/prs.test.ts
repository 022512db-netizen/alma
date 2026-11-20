import { describe, expect, it } from 'vitest';
import { HerdrPRs, parsePR, rollUpChecks, type Run } from './prs';

const prJSON = (o: Record<string, unknown> = {}) =>
    JSON.stringify({
        number: 12,
        url: 'https://github.com/o/r/pull/12',
        title: 'Fix it',
        state: 'OPEN',
        isDraft: false,
        headRefName: 'fix-it',
        baseRefName: 'main',
        isCrossRepository: false,
        mergeable: 'MERGEABLE',
        reviewDecision: '',
        statusCheckRollup: [{ status: 'COMPLETED', conclusion: 'SUCCESS' }],
        ...o,
    });

/** A fake git + gh: branches by folder, gh answers by folder. */
function fake(branches: Record<string, string>, gh: Record<string, string | Error>, calls: string[] = [], commits: Record<string, string> = {}): Run {
    return async (cmd, args, cwd) => {
        calls.push(`${cmd} ${args.join(' ')} @${cwd}`);
        if (cmd === 'git' && args[0] === 'rev-parse' && args[1] === 'HEAD') return (commits[cwd] ?? 'c0') + '\n';
        if (cmd === 'git' && args[0] === 'rev-parse') {
            if (!(cwd in branches)) throw new Error('fatal: not a git repository');
            return branches[cwd] + '\n';
        }
        if (cmd === 'git' && args[0] === 'symbolic-ref') return 'origin/main\n';
        if (cmd === 'gh' && args[0] === 'pr' && args[1] === 'view') {
            const a = gh[cwd];
            if (a instanceof Error) throw a;
            if (a === undefined) throw Object.assign(new Error('exit 1'), { stderr: 'no pull requests found for branch "x"' });
            return a;
        }
        if (cmd === 'gh' && args[0] === 'repo') return JSON.stringify({ squashMergeAllowed: true });
        if (cmd === 'gh' && args[0] === 'pr' && args[1] === 'merge') return '';
        throw new Error('unexpected ' + cmd);
    };
}

describe('rollUpChecks', () => {
    it('folds check runs and status contexts', () => {
        expect(rollUpChecks([])).toBeNull();
        expect(rollUpChecks(undefined)).toBeNull();
        expect(
            rollUpChecks([
                { status: 'COMPLETED', conclusion: 'SUCCESS' },
                { status: 'COMPLETED', conclusion: 'SKIPPED' },
            ])
        ).toBe('success');
        expect(rollUpChecks([{ status: 'IN_PROGRESS' }, { status: 'COMPLETED', conclusion: 'SUCCESS' }])).toBe('pending');
        expect(rollUpChecks([{ status: 'IN_PROGRESS' }, { status: 'COMPLETED', conclusion: 'FAILURE' }])).toBe('failure');
        expect(rollUpChecks([{ state: 'SUCCESS' }, { state: 'PENDING' }])).toBe('pending');
        expect(rollUpChecks([{ state: 'ERROR' }])).toBe('failure');
    });
});

describe('parsePR', () => {
    it('reads gh pr view', () => {
        expect(parsePR(prJSON(), 'fix-it')).toEqual({
            number: 12,
            url: 'https://github.com/o/r/pull/12',
            title: 'Fix it',
            state: 'OPEN',
            draft: false,
            branch: 'fix-it',
            base: 'main',
            checks: 'success',
            mergeable: 'MERGEABLE',
            review: null,
        });
    });

    it("drops a fork's PR whose head has the same name, and a different head", () => {
        expect(parsePR(prJSON({ isCrossRepository: true }), 'fix-it')).toBeNull();
        expect(parsePR(prJSON({ headRefName: 'other' }), 'fix-it')).toBeNull();
        expect(parsePR('not json', 'fix-it')).toBeNull();
    });
});

describe('HerdrPRs', () => {
    it('answers by pane, one lookup per folder', async () => {
        const calls: string[] = [];
        const prs = new HerdrPRs(fake({ '/a': 'fix-it', '/b': 'main', '/c': 'other' }, { '/a': prJSON() }, calls));
        const out = await prs.forPanes([
            { pane: 'p1', cwd: '/a' },
            { pane: 'p2', cwd: '/a' },
            { pane: 'p3', cwd: '/b' },
            { pane: 'p4', cwd: '/c' },
            { pane: 'p5', cwd: '/nope' },
        ]);
        expect(Object.keys(out).sort()).toEqual(['p1', 'p2']);
        expect(out.p1.number).toBe(12);
        // The default branch never asks gh.
        expect(calls.filter(c => c.startsWith('gh ')).map(c => c.split('@')[1])).toEqual(['/a', '/c']);
    });

    it('keeps an answer for a while, shorter while checks run', async () => {
        let t = 0;
        const calls: string[] = [];
        const gh: Record<string, string> = { '/a': prJSON({ statusCheckRollup: [{ status: 'IN_PROGRESS' }] }) };
        const prs = new HerdrPRs(fake({ '/a': 'fix-it' }, gh, calls), () => t);
        expect((await prs.forFolder('/a'))?.checks).toBe('pending');
        t = 20_000;
        await prs.forFolder('/a');
        const ghCalls = () => calls.filter(c => c.startsWith('gh ')).length;
        expect(ghCalls()).toBe(1);
        gh['/a'] = prJSON();
        t = 31_000;
        expect((await prs.forFolder('/a'))?.checks).toBe('success');
        expect(ghCalls()).toBe(2);
        t = 80_000;
        await prs.forFolder('/a');
        expect(ghCalls()).toBe(2);
    });

    it('keeps the last answer through a failure, and stops asking when gh is missing', async () => {
        let t = 0;
        const gh: Record<string, string | Error> = { '/a': prJSON() };
        const calls: string[] = [];
        const prs = new HerdrPRs(fake({ '/a': 'fix-it', '/b': 'b' }, gh, calls), () => t);
        expect((await prs.forFolder('/a'))?.number).toBe(12);
        gh['/a'] = Object.assign(new Error('exit 1'), { stderr: 'HTTP 502' });
        t = 61_000;
        expect((await prs.forFolder('/a'))?.number).toBe(12);
        gh['/b'] = Object.assign(new Error('spawn gh ENOENT'), { code: 'ENOENT' });
        expect(await prs.forFolder('/b')).toBeNull();
        const n = calls.filter(c => c.startsWith('gh ')).length;
        t = 200_000;
        await prs.forFolder('/a');
        expect(calls.filter(c => c.startsWith('gh ')).length).toBe(n);
    });

    it('shares one lookup between callers at the same time', async () => {
        const calls: string[] = [];
        const prs = new HerdrPRs(fake({ '/a': 'fix-it' }, { '/a': prJSON() }, calls));
        const [a, b] = await Promise.all([prs.forFolder('/a'), prs.forFolder('/a')]);
        expect(a?.number).toBe(12);
        expect(b?.number).toBe(12);
        expect(calls.filter(c => c.startsWith('gh ')).length).toBe(1);
    });

    it('merges only the PR the folder is still on, while open', async () => {
        const calls: string[] = [];
        const gh: Record<string, string> = { '/a': prJSON() };
        const prs = new HerdrPRs(fake({ '/a': 'fix-it' }, gh, calls));
        expect(await prs.merge('/a', 13)).toEqual({ ok: false, error: 'This folder is no longer on PR #13.' });
        expect(await prs.merge('/a', 12)).toEqual({ ok: true });
        expect(calls).toContain('gh pr merge 12 --squash @/a');
        gh['/a'] = prJSON({ state: 'MERGED' });
        expect(await prs.merge('/a', 12)).toEqual({ ok: false, error: 'PR #12 is already merged.' });
    });
    it('drops a merged PR once the folder has gone past it, keeps one it still stands on', async () => {
        const commits: Record<string, string> = { '/a': 'tip', '/b': 'later' };
        const gh = {
            '/a': prJSON({ state: 'MERGED', headRefOid: 'tip' }),
            '/b': prJSON({ state: 'MERGED', headRefOid: 'tip' }),
            '/c': prJSON({ state: 'OPEN', headRefOid: 'tip' }),
        };
        const prs = new HerdrPRs(fake({ '/a': 'fix-it', '/b': 'fix-it', '/c': 'fix-it' }, gh, [], commits));
        const out = await prs.forPanes([
            { pane: 'p1', cwd: '/a' },
            { pane: 'p2', cwd: '/b' },
            { pane: 'p3', cwd: '/c' },
        ]);
        // /b is a long-lived branch that went on after its PR merged; an
        // open PR shows whatever the local commit is (unpushed work).
        expect(Object.keys(out).sort()).toEqual(['p1', 'p3']);
        expect(out.p1).not.toHaveProperty('head');
        // A new commit on /a: the merged PR goes from the cached answer too.
        commits['/a'] = 'next';
        expect(await prs.forFolder('/a')).toBeNull();
    });
});
