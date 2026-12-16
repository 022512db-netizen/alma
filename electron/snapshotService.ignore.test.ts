import { execFileSync } from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { hasSnapshotIgnoreEntry, setSnapshotIgnoreModeReader, snapshotIgnoreModeFromSettingsJson, SnapshotService } from './snapshotService';

// config.json's ignorePatterns keep files out of snapshots, on top of the
// built-in defaults, and an edit applies to the next snapshot. (Discord: Asty)
describe('SnapshotService ignorePatterns', () => {
    let root: string;

    beforeEach(async () => {
        root = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-snap-ignore-'));
        for (const file of ['src/main.ts', 'src/app.log', 'datasets/a/b.csv', 'notes/secret/key.txt', 'node_modules/x/index.js']) {
            await fs.mkdir(path.dirname(path.join(root, file)), { recursive: true });
            await fs.writeFile(path.join(root, file), file);
        }
    });
    afterEach(async () => {
        await fs.rm(root, { recursive: true, force: true });
    });

    async function writeConfig(ignorePatterns: unknown) {
        await fs.mkdir(path.join(root, '.alma-snapshots'), { recursive: true });
        await fs.writeFile(path.join(root, '.alma-snapshots', 'config.json'), JSON.stringify({ version: 1, ignorePatterns }));
    }

    it('applies the configured globs with the defaults', async () => {
        await writeConfig(['datasets/**', 'secret', '*.log']);
        const service = new SnapshotService(root);
        const snap = await service.createSnapshot('first');
        expect(Object.keys(snap.index).sort()).toEqual([path.join('src', 'main.ts')]);
    });

    it('reads an edited config at the next snapshot', async () => {
        await writeConfig([]);
        const service = new SnapshotService(root);
        expect(Object.keys((await service.createSnapshot('one')).index)).toContain(path.join('datasets', 'a', 'b.csv'));
        await writeConfig(['datasets']);
        await fs.writeFile(path.join(root, 'src', 'main.ts'), 'changed');
        expect(Object.keys((await service.createSnapshot('two')).index)).not.toContain(path.join('datasets', 'a', 'b.csv'));
    });

    it('keeps the defaults when the config is broken', async () => {
        await fs.mkdir(path.join(root, '.alma-snapshots'), { recursive: true });
        await fs.writeFile(path.join(root, '.alma-snapshots', 'config.json'), '{ not json');
        const snap = await new SnapshotService(root).createSnapshot('broken');
        const files = Object.keys(snap.index);
        expect(files).toContain(path.join('datasets', 'a', 'b.csv'));
        expect(files.some(f => f.startsWith('node_modules'))).toBe(false);
    });
});

// A deleted thread's workspace goes to the trash and a new thread of the same
// title gets the same path; getSnapshotService's instance for that root
// snapshots it again from scratch instead of failing with ENOENT.
describe('SnapshotService after its workspace was trashed', () => {
    let parent: string;

    beforeEach(async () => {
        parent = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-snap-trash-'));
    });
    afterEach(async () => {
        await fs.rm(parent, { recursive: true, force: true });
    });

    it('starts over on the new folder at the same path', async () => {
        const root = path.join(parent, 'ok-8');
        await fs.mkdir(root, { recursive: true });
        await fs.writeFile(path.join(root, 'a.txt'), 'hello');
        const service = new SnapshotService(root);
        await service.createSnapshot('first');
        await fs.rm(root, { recursive: true, force: true });
        await fs.mkdir(root, { recursive: true });
        await fs.writeFile(path.join(root, 'b.txt'), 'new');
        const snap = await service.createSnapshot('again');
        expect(Object.keys(snap.index)).toEqual(['b.txt']);
        expect(snap.parentId).toBeNull();
        await fs.access(path.join(root, '.alma-snapshots', 'snapshots', `${snap.id}.json`));
    });
});

// Snapshot git ignore handling (Discord: 小布haly): never create/modify .gitignore
// in non-git directories or dirty tracked .gitignore by default; honor
// git.snapshotIgnoreMode ("exclude" | "gitignore" | "off"), equivalent patterns,
// info/exclude, global excludesFile, and git worktrees.
describe('SnapshotService git ignore handling', () => {
    let tmpBase: string;

    function git(cwd: string, args: string[]) {
        execFileSync('git', args, {
            cwd,
            stdio: 'pipe',
            env: {
                ...process.env,
                GIT_TERMINAL_PROMPT: '0',
                GIT_AUTHOR_NAME: 'Test',
                GIT_AUTHOR_EMAIL: 'test@example.com',
                GIT_COMMITTER_NAME: 'Test',
                GIT_COMMITTER_EMAIL: 'test@example.com',
            },
        });
    }

    async function initRepo(dir: string) {
        await fs.mkdir(dir, { recursive: true });
        git(dir, ['init']);
        // Isolate from the developer's machine-global core.excludesFile
        git(dir, ['config', 'core.excludesFile', path.join(dir, '.no-global-excludes')]);
        await fs.writeFile(path.join(dir, 'a.txt'), 'hello');
    }

    beforeEach(async () => {
        tmpBase = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-snap-git-'));
        setSnapshotIgnoreModeReader(() => 'exclude');
    });

    afterEach(async () => {
        setSnapshotIgnoreModeReader(null);
        await fs.rm(tmpBase, { recursive: true, force: true });
    });

    it('parses git.snapshotIgnoreMode from settings JSON with exclude default', () => {
        expect(snapshotIgnoreModeFromSettingsJson(undefined)).toBe('exclude');
        expect(snapshotIgnoreModeFromSettingsJson('')).toBe('exclude');
        expect(snapshotIgnoreModeFromSettingsJson('{}')).toBe('exclude');
        expect(snapshotIgnoreModeFromSettingsJson('{"git":{"snapshotIgnoreMode":"unknown"}}')).toBe('exclude');
        expect(snapshotIgnoreModeFromSettingsJson('{"git":{"snapshotIgnoreMode":"exclude"}}')).toBe('exclude');
        expect(snapshotIgnoreModeFromSettingsJson('{"git":{"snapshotIgnoreMode":"gitignore"}}')).toBe('gitignore');
        expect(snapshotIgnoreModeFromSettingsJson('{"git":{"snapshotIgnoreMode":"off"}}')).toBe('off');
    });

    it('recognizes equivalent .alma-snapshots ignore patterns', () => {
        for (const pat of [
            '.alma-snapshots',
            '.alma-snapshots/',
            '/.alma-snapshots',
            '/.alma-snapshots/',
            '.alma-snapshots/*',
            '/.alma-snapshots/*',
            '.alma-snapshots/**',
            '/.alma-snapshots/**',
            '**/.alma-snapshots',
            '**/.alma-snapshots/',
            '**/.alma-snapshots/**',
        ]) {
            expect(hasSnapshotIgnoreEntry(`foo\n${pat}\n`)).toBe(true);
        }
        expect(hasSnapshotIgnoreEntry('# .alma-snapshots\n!.alma-snapshots\nfoo\n')).toBe(false);
    });

    it('does not create or modify .gitignore in a non-git directory', async () => {
        const dir = path.join(tmpBase, 'plain');
        await fs.mkdir(dir, { recursive: true });
        await fs.writeFile(path.join(dir, 'a.txt'), 'hello');

        await new SnapshotService(dir).createSnapshot('plain-default');
        await expect(fs.access(path.join(dir, '.gitignore'))).rejects.toThrow();

        // Even under explicit gitignore mode, a non-git directory stays clean
        setSnapshotIgnoreModeReader(() => 'gitignore');
        await fs.writeFile(path.join(dir, '.gitignore'), 'existing');
        await new SnapshotService(dir).createSnapshot('plain-gitignore');
        expect(await fs.readFile(path.join(dir, '.gitignore'), 'utf8')).toBe('existing');
    });

    it('writes to .git/info/exclude by default without touching .gitignore', async () => {
        const repo = path.join(tmpBase, 'repo-exclude');
        await initRepo(repo);
        await fs.writeFile(path.join(repo, '.gitignore'), 'node_modules/\n');

        await new SnapshotService(repo).createSnapshot('first');

        expect(await fs.readFile(path.join(repo, '.gitignore'), 'utf8')).toBe('node_modules/\n');
        const exclude = await fs.readFile(path.join(repo, '.git', 'info', 'exclude'), 'utf8');
        expect(exclude.split('\n').map(l => l.trim())).toContain('.alma-snapshots');
    });

    it('does not duplicate or write when equivalent patterns already ignore .alma-snapshots', async () => {
        for (const [idx, pattern] of ['/.alma-snapshots', '.alma-snapshots/**', '.alma-snapshots/*', '.alma-snapshots/'].entries()) {
            const repo = path.join(tmpBase, `repo-equiv-${idx}`);
            await initRepo(repo);
            await fs.writeFile(path.join(repo, '.gitignore'), `${pattern}\n`);

            setSnapshotIgnoreModeReader(() => 'exclude');
            await new SnapshotService(repo).createSnapshot('exclude-check');
            const excludeBefore = await fs.readFile(path.join(repo, '.git', 'info', 'exclude'), 'utf8');
            expect(excludeBefore).not.toContain('.alma-snapshots');

            setSnapshotIgnoreModeReader(() => 'gitignore');
            await new SnapshotService(repo).createSnapshot('gitignore-check');
            expect(await fs.readFile(path.join(repo, '.gitignore'), 'utf8')).toBe(`${pattern}\n`);
        }
    });

    it('respects existing .git/info/exclude and global core.excludesFile', async () => {
        const repoInfo = path.join(tmpBase, 'repo-info');
        await initRepo(repoInfo);
        await fs.writeFile(path.join(repoInfo, '.git', 'info', 'exclude'), '/.alma-snapshots/\n');
        setSnapshotIgnoreModeReader(() => 'gitignore');
        await new SnapshotService(repoInfo).createSnapshot('info-already');
        await expect(fs.access(path.join(repoInfo, '.gitignore'))).rejects.toThrow();

        const repoGlobal = path.join(tmpBase, 'repo-global');
        await initRepo(repoGlobal);
        const globalExcludes = path.join(tmpBase, 'global-excludes');
        await fs.writeFile(globalExcludes, '.alma-snapshots/\n');
        git(repoGlobal, ['config', 'core.excludesFile', globalExcludes]);

        setSnapshotIgnoreModeReader(() => 'exclude');
        await new SnapshotService(repoGlobal).createSnapshot('global-exclude');
        expect(await fs.readFile(path.join(repoGlobal, '.git', 'info', 'exclude'), 'utf8')).not.toContain('.alma-snapshots');

        setSnapshotIgnoreModeReader(() => 'gitignore');
        await new SnapshotService(repoGlobal).createSnapshot('global-gitignore');
        await expect(fs.access(path.join(repoGlobal, '.gitignore'))).rejects.toThrow();
    });

    it('writes to common gitdir info/exclude for a git worktree (.git file)', async () => {
        const mainRepo = path.join(tmpBase, 'main-repo');
        await initRepo(mainRepo);
        git(mainRepo, ['add', 'a.txt']);
        git(mainRepo, ['commit', '-m', 'init']);

        const wt = path.join(tmpBase, 'wt-branch');
        git(mainRepo, ['worktree', 'add', '-b', 'feat', wt]);

        // Verify .git in worktree is a file
        expect((await fs.stat(path.join(wt, '.git'))).isFile()).toBe(true);

        await new SnapshotService(wt).createSnapshot('wt-first');
        await expect(fs.access(path.join(wt, '.gitignore'))).rejects.toThrow();

        const commonExclude = await fs.readFile(path.join(mainRepo, '.git', 'info', 'exclude'), 'utf8');
        expect(commonExclude.split('\n').map(l => l.trim())).toContain('.alma-snapshots');
    });

    it('appends to .gitignore in explicit gitignore mode and touches nothing in off mode', async () => {
        const repoGi = path.join(tmpBase, 'repo-gi');
        await initRepo(repoGi);
        await fs.writeFile(path.join(repoGi, '.gitignore'), 'foo');
        setSnapshotIgnoreModeReader(() => 'gitignore');
        await new SnapshotService(repoGi).createSnapshot('gi-first');
        expect(await fs.readFile(path.join(repoGi, '.gitignore'), 'utf8')).toBe('foo\n.alma-snapshots\n');

        const repoOff = path.join(tmpBase, 'repo-off');
        await initRepo(repoOff);
        setSnapshotIgnoreModeReader(() => 'off');
        await new SnapshotService(repoOff).createSnapshot('off-first');
        await expect(fs.access(path.join(repoOff, '.gitignore'))).rejects.toThrow();
        expect(await fs.readFile(path.join(repoOff, '.git', 'info', 'exclude'), 'utf8')).not.toContain('.alma-snapshots');
    });
});
