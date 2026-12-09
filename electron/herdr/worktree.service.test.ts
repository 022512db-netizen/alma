import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { HerdrService } from './index';

// A new chat asked for with `worktree`: the tab opens in a fresh worktree of
// the workspace's repository, the workspace remembers the choice, and its
// snapshot entry says it's a repository with that choice.

describe.skipIf(process.platform === 'win32')('HerdrService: chats in a worktree', () => {
    const dirs: string[] = [];
    const env = { ...process.env };
    afterEach(() => {
        process.env = { ...env };
        for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
    });

    function fake() {
        const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'alma-herdr-wt-')));
        dirs.push(root);
        process.env.ALMA_WORKTREES_DIR = path.join(root, 'worktrees');
        const repo = path.join(root, 'app');
        fs.mkdirSync(path.join(repo, 'web'), { recursive: true });
        const git = (...a: string[]) => execFileSync('git', a, { cwd: repo, env: { ...process.env, GIT_AUTHOR_NAME: 't', GIT_AUTHOR_EMAIL: 't@t', GIT_COMMITTER_NAME: 't', GIT_COMMITTER_EMAIL: 't@t' } });
        git('init', '-q', '-b', 'main');
        fs.writeFileSync(path.join(repo, 'web', 'x'), 'x');
        git('add', '.');
        git('commit', '-qm', 'x');
        process.env.ALMA_HERDR_AUTOSTART = '0';
        const svc = new HerdrService({ dataDir: path.join(root, 'data') });
        const s = svc as unknown as Record<string, any>;
        // Nothing of this computer's own herdr: the snapshot is the one below.
        s.hub.stop();
        s.core = null;
        const calls: [string, Record<string, unknown>][] = [];
        s.client = {
            call: async (m: string, p: Record<string, unknown>) => {
                calls.push([m, p]);
                return m === 'workspace.create' ? { workspace: { workspace_id: 'w9' }, root_pane: { pane_id: 'p9' } } : { tab: { workspace_id: p.workspace_id }, root_pane: { pane_id: 'p2' } };
            },
        };
        s.hub.backends = () => ({ herdr: true, core: false });
        const panes = [{ pane_id: 'p1', workspace_id: 'w1', cwd: path.join(repo, 'web') }];
        s.hub.snapshot = { workspaces: [{ workspace_id: 'w1' }], panes };
        return { s, svc, root, repo, calls, panes };
    }

    it('opens the tab in a new worktree, in the same subfolder, and remembers it', async () => {
        const { s, svc, root, calls, panes } = fake();
        const r = (await s.callDirect('tab.create', { workspace_id: 'w1', cwd: panes[0].cwd, worktree: true })) as { worktree: { path: string; branch: string } };
        expect(calls).toHaveLength(1);
        const [m, p] = calls[0];
        expect(m).toBe('tab.create');
        expect('worktree' in p).toBe(false);
        expect(r.worktree.path.startsWith(path.join(root, 'worktrees', 'app') + path.sep)).toBe(true);
        expect(p.cwd).toBe(path.join(r.worktree.path, 'web'));
        expect(fs.existsSync(path.join(p.cwd as string, 'x'))).toBe(true);
        expect(svc.worktrees.get('w1')).toEqual({ on: true, base: null });
        // The snapshot's workspace says so.
        const extras = s.hub.workspaceExtras('w1', panes);
        expect(extras).toMatchObject({ git_repo: true, worktree_setting: { on: true, base: null } });
    });

    it('tells the client asking under a progress id each step, then the opening', async () => {
        const { s, panes } = fake();
        const heard: Record<string, unknown>[] = [];
        s.hub.notify = (m: Record<string, unknown>) => heard.push(m);
        const r = (await s.callDirect('tab.create', { workspace_id: 'w1', cwd: panes[0].cwd, worktree: { progress: 'wt-1' } })) as { worktree: { branch: string } };
        expect(heard.every(m => m.type === 'worktree_progress' && m.id === 'wt-1')).toBe(true);
        // No remote: nothing to fetch; the base is the branch checked out.
        expect(heard.map(m => m.step)).toEqual(['repo', 'base', 'dir', 'branch', 'open']);
        expect(heard[0].detail).toBe('app');
        expect(heard[1].detail).toBe('HEAD');
        expect(String(heard[2].detail).endsWith(`/worktrees/app/${r.worktree.branch}`)).toBe(true);
        expect(heard[3].detail).toBe(r.worktree.branch);
        // Without an id, nobody hears.
        heard.length = 0;
        await s.callDirect('tab.create', { workspace_id: 'w1', cwd: panes[0].cwd, worktree: true });
        expect(heard).toEqual([]);
    });

    it('without worktree the call goes through untouched; a folder outside git has no switch', async () => {
        const { s, root, calls } = fake();
        await s.callDirect('tab.create', { workspace_id: 'w1', cwd: '/x', worktree: false });
        expect(calls).toEqual([['tab.create', { workspace_id: 'w1', cwd: '/x' }]]);
        expect(s.hub.workspaceExtras('w2', [{ pane_id: 'q', workspace_id: 'w2', cwd: root }])).toBeUndefined();
    });

    it('a new workspace in a worktree keeps the repo’s name as its label', async () => {
        const { s, svc, repo, calls } = fake();
        await s.callDirect('workspace.create', { cwd: repo, worktree: { base: 'main' } });
        expect(calls[0][1].label).toBe('app');
        expect(svc.worktrees.get('w9')).toEqual({ on: true, base: 'main' });
    });

    it('a git error comes back as the call’s error, and nothing opens', async () => {
        const { s, calls } = fake();
        await expect(s.callDirect('tab.create', { workspace_id: 'w1', worktree: { base: 'nope' } })).rejects.toMatchObject({ code: 'worktree_failed' });
        expect(calls).toHaveLength(0);
    });
});
