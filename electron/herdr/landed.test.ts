import { execFileSync } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { HerdrLandedCache, landedOf } from './landed';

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
