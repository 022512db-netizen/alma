import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import {
    type CliResult,
    type CliRunner,
    IssueCli,
    cliProblem,
    configRemotes,
    gitRemote,
    issueCardId,
    issueRefFrom,
    issueRemote,
    issueSig,
    issueSummary,
    issueSyncFrom,
    parseRemoteUrl,
    providerOf,
} from './issues';

// server-go/internal/board/issues_test.go checks the same vectors.
describe('shared vectors', () => {
    it('signs a title and body', () => {
        expect(issueSig('Fix login', 'It breaks on Safari')).toBe('de04b9376a804ca7');
        expect(issueSig('', '')).toBe('01ba4719c80b6fe9');
        expect(issueSig('中文', 'x')).toBe('7aa95e7b2e61ecd3');
    });
    it('gives an issue the same card id everywhere', () => {
        expect(issueCardId('b_abc123', 'github.com/acme/app#12')).toBe('c_ozq7eq');
        expect(issueCardId('b_x', 'gitea.example.com:3000/team/tool#1')).toBe('c_kjk3ec');
    });
    it.each([
        ['git@github.com:acme/app.git', 'github.com', 'acme/app'],
        ['https://github.com/acme/app', 'github.com', 'acme/app'],
        ['https://user@GitHub.com/acme/app.git/', 'github.com', 'acme/app'],
        ['ssh://git@gitea.example.com:2222/team/tool.git', 'gitea.example.com', 'team/tool'],
        ['https://gitea.example.com:3000/team/tool.git', 'gitea.example.com:3000', 'team/tool'],
        ['http://git.local/sub/group/repo', 'git.local', 'group/repo'],
        ['git://codeberg.org/a/b.git', 'codeberg.org', 'a/b'],
        ['ghe.corp.com:org/repo', 'ghe.corp.com', 'org/repo'],
    ])('reads %s', (url, host, repo) => {
        expect(parseRemoteUrl(url)).toEqual({ host, repo });
    });
    it.each(['C:/code/app', '/srv/git/app.git', 'file:///srv/app.git', 'https://github.com/only', '', 'not a url'])('refuses %s', url => {
        expect(parseRemoteUrl(url)).toBeNull();
    });
});

describe('the repo of a folder', () => {
    let root: string;
    const env = (extra: Record<string, string> = {}) => ({ env: { ...extra }, home: path.join(root, 'home'), platform: 'linux' });
    beforeEach(() => {
        root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'issues-')));
    });
    afterEach(() => fs.rmSync(root, { recursive: true, force: true }));
    const repo = (dir: string, config: string) => {
        fs.mkdirSync(path.join(dir, '.git'), { recursive: true });
        fs.writeFileSync(path.join(dir, '.git', 'config'), config);
    };

    it('prefers upstream, then origin', () => {
        expect(configRemotes('[core]\n\tbare = false\n[remote "origin"]\n\turl = git@github.com:me/app.git\n[remote "upstream"]\n\turl = https://github.com/acme/app\n')).toEqual([
            ['origin', 'git@github.com:me/app.git'],
            ['upstream', 'https://github.com/acme/app'],
        ]);
        const dir = path.join(root, 'app');
        repo(dir, '[remote "origin"]\n\turl = git@github.com:me/app.git\n[remote "upstream"]\n\turl = https://github.com/acme/app\n');
        fs.mkdirSync(path.join(dir, 'src', 'deep'), { recursive: true });
        expect(gitRemote(path.join(dir, 'src', 'deep'))).toEqual({ host: 'github.com', repo: 'acme/app' });
    });

    it("follows a worktree to its main checkout's config", () => {
        const main = path.join(root, 'main');
        repo(main, '[remote "origin"]\n\turl = git@github.com:acme/app.git\n');
        const gitDir = path.join(main, '.git', 'worktrees', 'wt');
        fs.mkdirSync(gitDir, { recursive: true });
        fs.writeFileSync(path.join(gitDir, 'commondir'), '../..\n');
        const wt = path.join(root, 'wt');
        fs.mkdirSync(wt);
        fs.writeFileSync(path.join(wt, '.git'), `gitdir: ${gitDir}\n`);
        expect(gitRemote(wt)).toEqual({ host: 'github.com', repo: 'acme/app' });
    });

    it('knows GitHub, Enterprise hosts gh is logged in to, and Gitea hosts', () => {
        const e = env();
        expect(providerOf('github.com', e)).toBe('github');
        expect(providerOf('git.corp.com', e)).toBeNull();
        expect(providerOf('gitea.corp.com', e)).toBe('gitea');
        expect(providerOf('codeberg.org', e)).toBe('gitea');
        expect(providerOf('github.corp.com', e)).toBe('github');
        fs.mkdirSync(path.join(root, 'home', '.config', 'gh'), { recursive: true });
        fs.writeFileSync(path.join(root, 'home', '.config', 'gh', 'hosts.yml'), 'git.corp.com:\n    user: me\n');
        expect(providerOf('git.corp.com', e)).toBe('github');
        // A host named inside another is not it.
        expect(providerOf('corp.com', e)).toBeNull();
        const cfg = path.join(root, 'gtcfg');
        fs.mkdirSync(cfg);
        fs.writeFileSync(path.join(cfg, 'hosts.yml'), 'hosts:\n  code.team.dev:\n    user: me\n');
        expect(providerOf('code.team.dev', env({ GITEA_CLI_CONFIG_DIR: cfg }))).toBe('gitea');
        fs.mkdirSync(path.join(root, 'home', '.config', 'tea'), { recursive: true });
        fs.writeFileSync(path.join(root, 'home', '.config', 'tea', 'config.yml'), 'logins:\n  - name: t\n    url: https://tea.team.dev\n');
        expect(providerOf('tea.team.dev', e)).toBe('gitea');
        const dir = path.join(root, 'tool');
        repo(dir, '[remote "origin"]\n\turl = ssh://git@tea.team.dev:2222/team/tool.git\n');
        expect(issueRemote(dir, e)).toEqual({ provider: 'gitea', host: 'tea.team.dev', repo: 'team/tool' });
        expect(issueRemote(root, e)).toBeNull();
    });
});

describe('what the project file keeps', () => {
    it('takes a sync and a ref, and leaves out what is not one', () => {
        expect(issueSyncFrom({ provider: 'github', host: 'GitHub.com', repo: 'acme/app', label: ' alma ', close: true, skip: [9, 3, 3, -1, 2.5, 'x'] })).toEqual({
            provider: 'github',
            host: 'github.com',
            repo: 'acme/app',
            label: 'alma',
            skip: [3, 9],
        });
        expect(issueSyncFrom({ provider: 'gitea', host: 'h', repo: 'a/b', close: false })).toEqual({ provider: 'gitea', host: 'h', repo: 'a/b', close: false });
        expect(issueSyncFrom({ provider: 'gitlab', host: 'h', repo: 'a/b' })).toBeUndefined();
        expect(issueSyncFrom({ provider: 'github', host: 'h', repo: 'a/b/c' })).toBeUndefined();
        expect(issueRefFrom({ provider: 'github', host: 'github.com', repo: 'acme/app', number: 4, url: 'u', sig: 's', closed: false })).toEqual({
            provider: 'github',
            host: 'github.com',
            repo: 'acme/app',
            number: 4,
            url: 'u',
            sig: 's',
        });
        expect(issueRefFrom({ provider: 'github', host: 'github.com', repo: 'acme/app', number: 0 })).toBeUndefined();
    });

    it('sums a card up for its issue', () => {
        expect(issueSummary('Ship', undefined)).toBe('Done in Alma (board "Ship").');
        expect(issueSummary('Ship', '  Fixed it in https://github.com/acme/app/pull/77 today. ')).toBe(
            'Done in Alma (board "Ship").\n\nFixed it in https://github.com/acme/app/pull/77 today.\n\nPR: https://github.com/acme/app/pull/77'
        );
        const long = issueSummary('S', 'x'.repeat(5000));
        expect(long.length).toBeLessThan(1100);
        expect(long.endsWith('…')).toBe(true);
    });
});

describe('IssueCli', () => {
    const gh = { provider: 'github' as const, host: 'github.com', repo: 'acme/app' };
    const ghe = { provider: 'github' as const, host: 'ghe.corp.com', repo: 'acme/app' };
    const gitea = { provider: 'gitea' as const, host: 'gitea.team.dev', repo: 'team/tool' };
    const ok = (stdout = ''): CliResult => ({ code: 0, stdout, stderr: '' });
    const fake = (answer: (cmd: string, args: string[]) => CliResult) => {
        const calls: string[][] = [];
        const run: CliRunner = async (cmd, args) => {
            calls.push([cmd, ...args]);
            return answer(cmd, args);
        };
        return { calls, cli: new IssueCli(run) };
    };

    it('lists with gh, on github.com and Enterprise', async () => {
        const { calls, cli } = fake(() => ok(JSON.stringify([{ number: 3, title: 'T', body: 'B', url: 'https://github.com/acme/app/issues/3', state: 'OPEN' }])));
        expect(await cli.list(gh, { state: 'open', label: 'alma' })).toEqual({ issues: [{ number: 3, title: 'T', body: 'B', url: 'https://github.com/acme/app/issues/3', open: true }] });
        expect(calls[0]).toEqual(['gh', 'issue', 'list', '--repo', 'acme/app', '--state', 'open', '--limit', '100', '--json', 'number,title,body,url,state', '--label', 'alma']);
        await cli.list(ghe, { state: 'open' });
        expect(calls[1].slice(0, 5)).toEqual(['gh', 'issue', 'list', '--repo', 'ghe.corp.com/acme/app']);
    });

    it('uses gt when it is Gitea’s, else tea', async () => {
        const gt = fake((_cmd, args) => (args[1] === '--help' ? ok('Work with Gitea issues') : ok('[]')));
        await gt.cli.list(gitea, { state: 'open' });
        await gt.cli.list(gitea, { state: 'open' });
        expect(gt.calls.map(c => c[0])).toEqual(['gt', 'gt', 'gt']);
        expect(gt.calls[1].slice(0, 5)).toEqual(['gt', 'issue', 'list', '--repo', 'gitea.team.dev/team/tool']);

        // Graphite's gt is not it.
        const tea = fake(cmd =>
            cmd === 'gt' ? ok('Graphite stacks') : ok(JSON.stringify([{ index: '5', title: 'T', body: '', state: 'open', url: 'https://gitea.team.dev/team/tool/issues/5' }]))
        );
        expect(await tea.cli.list(gitea, { state: 'open', label: 'x' })).toEqual({
            issues: [{ number: 5, title: 'T', body: '', url: 'https://gitea.team.dev/team/tool/issues/5', open: true }],
        });
        expect(tea.calls[1]).toEqual([
            'tea',
            'issues',
            'list',
            '--repo',
            'team/tool',
            '--state',
            'open',
            '--limit',
            '100',
            '--fields',
            'index,title,body,state,url',
            '--output',
            'json',
            '--labels',
            'x',
        ]);
    });

    it('says what to run when the CLI is missing or logged out', async () => {
        const missing = fake(() => ({ code: -1, stdout: '', stderr: '', missing: true }));
        const r = await missing.cli.list(gh, { state: 'open' });
        expect(r).toEqual({ error: expect.stringContaining('gh auth login') });
        expect((r as { error: string }).error).toContain('https://cli.github.com');
        expect(await missing.cli.list(gitea, { state: 'open' })).toEqual({ error: expect.stringContaining('gt auth login --host https://gitea.team.dev') });

        const out = fake(() => ({ code: 4, stdout: '', stderr: 'To get started with GitHub CLI, please run:  gh auth login' }));
        expect(await out.cli.list(ghe, { state: 'open' })).toEqual({ error: '`gh` is not logged in to ghe.corp.com: run `gh auth login --hostname ghe.corp.com`' });

        expect(cliProblem('tea', 'g.dev', 'issues list', { code: 1, stdout: '', stderr: 'Error: no login found' })).toBe('`tea` has no login for g.dev: run `tea login add --url https://g.dev`');
        expect(cliProblem('gh', 'github.com', 'issue list', { code: 1, stdout: '', stderr: 'API rate limit exceeded' })).toContain('rate limit');
        expect(cliProblem('gh', 'github.com', 'issue list', { code: 1, stdout: '', stderr: 'boom\nmore' })).toBe('`gh issue list` failed: boom');
    });

    it('closes with a comment, and takes an issue already closed as closed', async () => {
        const { calls, cli } = fake(() => ok());
        expect(await cli.close(gh, 7, 'Done.')).toEqual({ ok: true });
        expect(calls[0]).toEqual(['gh', 'issue', 'close', '7', '--repo', 'acme/app', '--comment', 'Done.']);
        const already = fake(() => ({ code: 1, stdout: '', stderr: '! Issue #7 (x) is already closed' }));
        expect(await already.cli.close(gh, 7, 'Done.')).toEqual({ ok: true });

        const tea = fake(cmd => (cmd === 'gt' ? { code: -1, stdout: '', stderr: '', missing: true } : ok()));
        expect(await tea.cli.close(gitea, 2, 'Done.')).toEqual({ ok: true });
        expect(tea.calls.slice(1)).toEqual([
            ['tea', 'comment', '2', 'Done.', '--repo', 'team/tool'],
            ['tea', 'issues', 'close', '2', '--repo', 'team/tool'],
        ]);
    });

    it('opens an issue and reads its number', async () => {
        const { calls, cli } = fake(() => ok('https://github.com/acme/app/issues/41\n'));
        expect(await cli.create(gh, 'T', 'B', 'alma')).toEqual({ number: 41, url: 'https://github.com/acme/app/issues/41' });
        expect(calls[0]).toEqual(['gh', 'issue', 'create', '--repo', 'acme/app', '--title', 'T', '--body', 'B', '--label', 'alma']);
    });

    it('looks up issues missing from the open list, skipping one that is gone', async () => {
        const { cli } = fake((_cmd, args) =>
            args[2] === '1' ? { code: 1, stdout: '', stderr: 'GraphQL: Could not resolve to an issue' } : ok(JSON.stringify({ number: Number(args[2]), title: 't', body: '', url: 'u', state: 'CLOSED' }))
        );
        expect(await cli.check(gh, [1, 2])).toEqual({ issues: [{ number: 2, title: 't', body: '', url: 'u', open: false }] });
    });
});
