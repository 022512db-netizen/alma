import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { browseLocalDirectory, createLocalDirectory, listWindowsDrives, LocalBrowseError, resolveBrowsePath, THIS_PC } from './localDirectoryBrowse';

describe('browseLocalDirectory', () => {
    let home: string;

    beforeAll(() => {
        home = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'alma-browse-')));
        for (const d of ['beta', 'Alpha', 'project10', 'project2', '.hidden', 'beta/inner']) fs.mkdirSync(path.join(home, d));
        fs.writeFileSync(path.join(home, 'file.txt'), 'secret');
        fs.symlinkSync(path.join(home, 'beta'), path.join(home, 'link-to-beta'));
        fs.symlinkSync(path.join(home, 'missing'), path.join(home, 'broken-link'));
    });

    afterAll(() => {
        fs.rmSync(home, { recursive: true, force: true });
    });

    it('defaults to home and lists folders only, sorted, without hidden ones', async () => {
        const r = await browseLocalDirectory(undefined, { homeDir: home });
        expect(r.path).toBe(home);
        expect(r.home).toBe(home);
        expect(r.parent).toBe(path.dirname(home));
        expect(r.entries.map(e => e.name)).toEqual(['Alpha', 'beta', 'link-to-beta', 'project2', 'project10']);
        expect(r.entries[0].path).toBe(path.join(home, 'Alpha'));
        expect(r.truncated).toBe(false);
    });

    it('includes hidden folders when asked', async () => {
        const r = await browseLocalDirectory('~', { homeDir: home, showHidden: true });
        expect(r.entries.map(e => e.name)).toContain('.hidden');
    });

    it('expands ~/ and descends', async () => {
        const r = await browseLocalDirectory('~/beta', { homeDir: home });
        expect(r.path).toBe(path.join(home, 'beta'));
        expect(r.entries.map(e => e.name)).toEqual(['inner']);
    });

    it('caps the entries and says so', async () => {
        const r = await browseLocalDirectory(home, { homeDir: home, limit: 2 });
        expect(r.entries).toHaveLength(2);
        expect(r.truncated).toBe(true);
    });

    it('has no parent at the filesystem root', async () => {
        if (process.platform === 'win32') return; // a drive root's parent is This PC
        const root = path.parse(home).root;
        const r = await browseLocalDirectory(root, { homeDir: home });
        expect(r.parent).toBeNull();
    });

    it('maps a missing folder to 404 and a file to 400', async () => {
        await expect(browseLocalDirectory(path.join(home, 'nope'), { homeDir: home })).rejects.toMatchObject({ status: 404 });
        const err = await browseLocalDirectory(path.join(home, 'file.txt'), { homeDir: home }).catch(e => e);
        expect(err).toBeInstanceOf(LocalBrowseError);
        expect(err.status).toBe(400);
    });

    it('resolves relative paths against home', () => {
        expect(resolveBrowsePath('code', '/h')).toBe(path.resolve('/h', 'code'));
        expect(resolveBrowsePath('  ', '/h')).toBe('/h');
    });

    it('lists the drives as This PC on Windows, a place to pass through', async () => {
        const r = await browseLocalDirectory(THIS_PC, { homeDir: home, platform: 'win32', listDrives: async () => ['C:\\', 'D:\\'] });
        expect(r).toEqual({
            path: THIS_PC,
            parent: null,
            home,
            entries: [
                { name: 'C:', path: 'C:\\' },
                { name: 'D:', path: 'D:\\' },
            ],
            truncated: false,
            drives: true,
        });
    });

    it('treats This PC as an ordinary name off Windows', async () => {
        if (process.platform === 'win32') return;
        await expect(browseLocalDirectory(THIS_PC, { homeDir: home, platform: 'linux' })).rejects.toMatchObject({ status: 404 });
    });

    it.runIf(process.platform === 'win32')('goes up from a drive root to This PC, which lists the system drive', async () => {
        const systemRoot = path.parse(os.homedir()).root;
        const r = await browseLocalDirectory(systemRoot, { homeDir: home });
        expect(r.parent).toBe(THIS_PC);
        expect(r.drives).toBeUndefined();
        const pc = await browseLocalDirectory(r.parent!, { homeDir: home });
        expect(pc.drives).toBe(true);
        expect(pc.entries.map(e => e.path)).toContain(systemRoot.toUpperCase());
        expect(await listWindowsDrives()).toContain(systemRoot.toUpperCase());
    });
});

describe('createLocalDirectory', () => {
    let home: string;

    beforeAll(() => {
        home = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'alma-mkdir-')));
        fs.mkdirSync(path.join(home, 'taken'));
        fs.writeFileSync(path.join(home, 'file.txt'), 'x');
    });

    afterAll(() => {
        fs.rmSync(home, { recursive: true, force: true });
    });

    it('makes a folder in the parent, home by default', async () => {
        expect(await createLocalDirectory(undefined, ' fresh ', { homeDir: home })).toEqual({ path: path.join(home, 'fresh') });
        expect(fs.statSync(path.join(home, 'fresh')).isDirectory()).toBe(true);
        expect(await createLocalDirectory('~/fresh', '新项目', { homeDir: home })).toEqual({ path: path.join(home, 'fresh', '新项目') });
    });

    it('refuses bad names, existing folders, missing parents and files', async () => {
        for (const name of ['', '  ', '.', '..', 'a/b', 'x\0y']) {
            await expect(createLocalDirectory(home, name, { homeDir: home })).rejects.toMatchObject({ status: 400 });
        }
        await expect(createLocalDirectory(home, 'a:b', { homeDir: home, platform: 'win32' })).rejects.toMatchObject({ status: 400 });
        await expect(createLocalDirectory(home, 'taken', { homeDir: home })).rejects.toMatchObject({ status: 409 });
        await expect(createLocalDirectory(path.join(home, 'nope'), 'x', { homeDir: home })).rejects.toMatchObject({ status: 404 });
        await expect(createLocalDirectory(path.join(home, 'file.txt'), 'x', { homeDir: home })).rejects.toBeInstanceOf(LocalBrowseError);
        await expect(createLocalDirectory(THIS_PC, 'x', { homeDir: home })).rejects.toMatchObject({ status: 400 });
    });
});
