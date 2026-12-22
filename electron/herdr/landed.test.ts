import { execFileSync } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { HerdrLandedCache, landedOf, landedOwn, landedTimes } from './landed';

const git = (cwd: string, ...args: string[]) =>
    execFileSync('git', ['-c', 'user.name=t', '-c', 'user.email=t@t', '-c', 'commit.gpgsign=false', ...args], { cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });

let root = '';
let remote = '';
let clone = '';

beforeAll(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), 'landed-'));
    remote = path.join(root, 'remote.git');
    clone = path.join(root, 'clone');
    execFileSync('git', ['init', '-q', '--bare', '-b', 'main', remote]);
    execFileSync('git', ['clone', '-q', remote, clone], { stdio: 'ignore' });
    git(clone, 'checkout', '-q', '-b', 'main');
    fs.writeFileSync(path.join(clone, 'a.txt'), 'a\n');
    git(clone, 'add', '.');
    git(clone, 'commit', '-q', '-m', 'one');
    git(clone, 'push', '-q', '-u', 'origin', 'main');
    git(clone, 'remote', 'set-head', 'origin', 'main');
});

afterAll(() => {
    if (root) fs.rmSync(root, { recursive: true, force: true });
});

describe('landedOf', () => {
    it('is null outside a repository', async () => {
        expect(await landedOf(root)).toBeNull();
    });

    it('is null in a repository without a remote default branch', async () => {
        const solo = path.join(root, 'solo');
        fs.mkdirSync(solo);
        git(solo, 'init', '-q');
        fs.writeFileSync(path.join(solo, 'x'), 'x');
        git(solo, 'add', '.');
        git(solo, 'commit', '-q', '-m', 'x');
        expect(await landedOf(solo)).toBeNull();
    });

    it('walks a branch from dirty to ahead to landed by a squash merge', async () => {
        expect(await landedOf(clone)).toEqual({ state: 'landed', branch: 'main', base: 'origin/main', ahead: 0, changes: 0 });

        const wt = path.join(root, 'wt');
        git(clone, 'worktree', 'add', '-q', '-b', 'feature', wt, 'origin/main');
        fs.writeFileSync(path.join(wt, 'b.txt'), 'b\n');
        expect(await landedOf(wt)).toMatchObject({ state: 'dirty', branch: 'feature', changes: 1, ahead: 0 });

        git(wt, 'add', '.');
        git(wt, 'commit', '-q', '-m', 'b');
        fs.writeFileSync(path.join(wt, 'b.txt'), 'b\nc\n');
        git(wt, 'commit', '-q', '-am', 'c');
        expect(await landedOf(wt)).toMatchObject({ state: 'ahead', ahead: 2, changes: 0 });

        // Squashed onto main and pushed from the main checkout: no commit of
        // the branch is in main, its changes are.
        git(clone, 'merge', '-q', '--squash', 'feature');
        git(clone, 'commit', '-q', '-m', 'feature (squashed)');
        git(clone, 'push', '-q', 'origin', 'main');
        expect(await landedOf(wt)).toMatchObject({ state: 'landed', ahead: 0 });
        expect(await landedOf(clone)).toMatchObject({ state: 'landed' });
    });

    it('counts a local commit not pushed to the default branch as ahead', async () => {
        fs.writeFileSync(path.join(clone, 'd.txt'), 'd\n');
        git(clone, 'add', '.');
        git(clone, 'commit', '-q', '-m', 'd');
        expect(await landedOf(clone)).toMatchObject({ state: 'ahead', ahead: 1, branch: 'main' });
        git(clone, 'push', '-q', 'origin', 'main');
        expect(await landedOf(clone)).toMatchObject({ state: 'landed', ahead: 0 });
    });
});

describe('landed after main moved on', () => {
    it('reads a squashed or rebased branch whose lines main changed since as landed', async () => {
        const write = (dir: string, name: string, body: string) => fs.writeFileSync(path.join(dir, name), body);
        git(clone, 'pull', '-q', '--ff-only');
        const sq = path.join(root, 'sq');
        git(clone, 'worktree', 'add', '-q', '-b', 'sq', sq, 'origin/main');
        write(sq, 'm.txt', 'first line here\nsecond line changed by sq\nthird line here\n');
        git(sq, 'add', '.');
        git(sq, 'commit', '-q', '-m', 'sq one');
        write(sq, 'n.txt', 'a new file from sq\n');
        git(sq, 'add', '.');
        git(sq, 'commit', '-q', '-m', 'sq two');
        git(clone, 'merge', '-q', '--squash', 'sq');
        git(clone, 'commit', '-q', '-m', 'sq (squashed)');
        write(clone, 'm.txt', 'first line here\nsecond line reworded on main\nthird line here\n');
        write(clone, 'n.txt', 'a new file from sq, edited on main\n');
        git(clone, 'commit', '-q', '-am', 'reword');
        git(clone, 'push', '-q', 'origin', 'main');
        expect(await landedOf(sq)).toMatchObject({ state: 'landed', ahead: 0 });

        const own = path.join(root, 'own');
        git(clone, 'worktree', 'add', '-q', '-b', 'own', own, 'origin/main');
        write(own, 'e.txt', 'never merged anywhere\nanother line not on main\n');
        git(own, 'add', '.');
        git(own, 'commit', '-q', '-m', 'own');
        write(clone, 'e.txt', 'never merged anywhere\n');
        git(clone, 'add', '.');
        git(clone, 'commit', '-q', '-m', 'half of own');
        git(clone, 'push', '-q', 'origin', 'main');
        expect(await landedOf(own)).toMatchObject({ state: 'ahead', ahead: 1 });
    });
});

describe('landedOwn', () => {
    const min = 60_000;
    const dirty = { state: 'dirty' as const, branch: 'main', base: 'origin/main', ahead: 0, changes: 3 };
    const times = [100 * min, 200 * min, 0];
    it('counts a shared folder\'s changes only on the chats that ran when they were written', () => {
        expect(landedOwn(dirty, times, { pane: 'p', cwd: '/a' })).toBe(dirty);
        expect(landedOwn(dirty, times, { pane: 'p', cwd: '/a', since: 90 * min, active: 110 * min })).toMatchObject({ state: 'dirty', changes: 2 });
        expect(landedOwn(dirty, times, { pane: 'p', cwd: '/a', since: 300 * min, active: 310 * min })).toMatchObject({ state: 'dirty', changes: 1 });
        expect(landedOwn(dirty, times, { pane: 'p', cwd: '/a', since: 201 * min })).toMatchObject({ changes: 2 });
        expect(landedOwn(dirty, [100 * min, 200 * min, 210 * min], { pane: 'p', cwd: '/a', since: 300 * min })).toMatchObject({ state: 'landed', changes: 0 });
        expect(landedOwn({ ...dirty, changes: 1, ahead: 2 }, [100 * min], { pane: 'p', cwd: '/a', since: 300 * min })).toMatchObject({ state: 'ahead', ahead: 2 });
        expect(landedOwn(dirty, times.slice(0, 2), { pane: 'p', cwd: '/a', since: 300 * min })).toBe(dirty);
    });

    it('times each change by its file, a deleted one by its folder', () => {
        const top = fs.mkdtempSync(path.join(os.tmpdir(), 'landed-times-'));
        fs.mkdirSync(path.join(top, 'dir'));
        fs.writeFileSync(path.join(top, 'dir', 'a b.txt'), '');
        fs.writeFileSync(path.join(top, 'new.txt'), '');
        fs.writeFileSync(path.join(top, 'é.txt'), '');
        const old = new Date(Date.now() - 3600_000);
        const older = new Date(old.getTime() - 3600_000);
        fs.utimesSync(path.join(top, 'dir'), old, old);
        fs.utimesSync(path.join(top, 'é.txt'), older, older);
        const got = landedTimes(top, [' M "dir/a b.txt"', 'R  old.txt -> new.txt', ' D dir/gone.txt', '?? "\\303\\251.txt"', 'x']);
        expect(got[0]).toBeGreaterThan(0);
        expect(got[1]).toBeGreaterThan(0);
        expect(Math.abs(got[2] - old.getTime())).toBeLessThan(1000);
        expect(Math.abs(got[3] - older.getTime())).toBeLessThan(1000);
        expect(got[4]).toBe(0);
        fs.rmSync(top, { recursive: true, force: true });
    });
});

describe('HerdrLandedCache', () => {
    it('asks once per folder and keeps the answer a while', async () => {
        const calls: string[] = [];
        let t = 0;
        const c = new HerdrLandedCache(
            async (args, cwd) => {
                calls.push(`${args[0]} @${cwd}`);
                if (args[0] === 'rev-parse' && args[1] === '--abbrev-ref') return 'main\n';
                if (args[0] === 'symbolic-ref') return 'origin/main\n';
                if (args[0] === 'status') return cwd === '/a' ? ' M x\n?? y\n' : '';
                if (args[0] === 'rev-list') return '0\n';
                throw new Error('unexpected');
            },
            () => t
        );
        const out = await c.forPanes([
            { pane: 'p1', cwd: '/a' },
            { pane: 'p2', cwd: '/a' },
            { pane: 'p3', cwd: '/b' },
            { pane: 'p4', cwd: '' },
        ]);
        expect(out.p1).toEqual({ state: 'dirty', branch: 'main', base: 'origin/main', ahead: 0, changes: 2 });
        expect(out.p2).toBe(out.p1);
        expect(out.p3.state).toBe('landed');
        expect(out.p4).toBeUndefined();
        const n = calls.length;
        t = 10_000;
        await c.forPanes([{ pane: 'p1', cwd: '/a' }]);
        expect(calls.length).toBe(n);
        t = 30_000;
        await c.forPanes([{ pane: 'p1', cwd: '/a' }]);
        expect(calls.length).toBeGreaterThan(n);
    });
});
