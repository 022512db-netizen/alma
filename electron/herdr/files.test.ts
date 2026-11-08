import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import { listFolders, makeFolder, paneFilePath } from './files';

const base = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-files-')));
const root = path.join(base, 'project');
fs.mkdirSync(path.join(root, 'src'), { recursive: true });
fs.writeFileSync(path.join(root, 'src', 'a.ts'), 'a');
fs.writeFileSync(path.join(base, 'secret.txt'), 's');
fs.symlinkSync(path.join(base, 'secret.txt'), path.join(root, 'out-link'));
fs.symlinkSync(path.join(root, 'src', 'a.ts'), path.join(root, 'in-link'));
fs.mkdirSync(path.join(base, 'project-other'));

afterAll(() => fs.rmSync(base, { recursive: true, force: true }));

describe('paneFilePath', () => {
    it('finds files and folders inside the root', () => {
        expect(paneFilePath(root, '')).toBe(root);
        expect(paneFilePath(root, 'src')).toBe(path.join(root, 'src'));
        expect(paneFilePath(root, 'src/a.ts')).toBe(path.join(root, 'src', 'a.ts'));
        expect(paneFilePath(root, 'in-link')).toBe(path.join(root, 'src', 'a.ts'));
    });

    it('reads a leading slash as relative to the root', () => {
        expect(paneFilePath(root, '/src/a.ts')).toBe(path.join(root, 'src', 'a.ts'));
        expect(paneFilePath(root, path.join(base, 'secret.txt'))).toBeNull();
    });

    it('refuses what leads out', () => {
        expect(paneFilePath(root, '../secret.txt')).toBeNull();
        expect(paneFilePath(root, 'src/../../secret.txt')).toBeNull();
        expect(paneFilePath(root, 'out-link')).toBeNull();
        expect(paneFilePath(root, '../project-other')).toBeNull();
    });

    it('returns null for what is not there', () => {
        expect(paneFilePath(root, 'missing.txt')).toBeNull();
        expect(paneFilePath(path.join(base, 'gone'), '')).toBeNull();
    });
});

describe('listFolders', () => {
    it('lists subfolders, sorted, without hidden ones or files', async () => {
        fs.mkdirSync(path.join(root, '.git'), { recursive: true });
        fs.mkdirSync(path.join(root, 'Docs'), { recursive: true });
        fs.symlinkSync(path.join(root, 'Docs'), path.join(root, 'docs-link'));
        const l = await listFolders(root, { home: base });
        expect(l.path).toBe(root);
        expect(l.parent).toBe(base);
        expect(l.dirs).toEqual(['Docs', 'docs-link', 'src']);
        expect((await listFolders(root, { hidden: true, home: base })).dirs).toContain('.git');
    });

    it('starts at home and reads ~/', async () => {
        expect((await listFolders('', { home: base })).path).toBe(base);
        expect((await listFolders('~/project', { home: base })).path).toBe(root);
    });

    it('has no parent at the top of the disk', async () => {
        expect((await listFolders(path.parse(base).root, { home: base })).parent).toBeNull();
    });

    it('refuses a relative path and a missing folder', async () => {
        await expect(listFolders('project', { home: base })).rejects.toMatchObject({ status: 400 });
        await expect(listFolders(path.join(base, 'nope'), { home: base })).rejects.toMatchObject({ code: 'ENOENT' });
    });
});

describe('makeFolder', () => {
    it('makes one folder and refuses names that are not one', async () => {
        const p = await makeFolder('~/project', 'new one', { home: base });
        expect(p).toBe(path.join(root, 'new one'));
        expect(fs.statSync(p).isDirectory()).toBe(true);
        await expect(makeFolder(root, 'new one', { home: base })).rejects.toMatchObject({ code: 'EEXIST' });
        for (const bad of ['', ' ', '.', '..', 'a/b', 'a\\b']) {
            await expect(makeFolder(root, bad, { home: base })).rejects.toMatchObject({ status: 400 });
        }
    });
});
