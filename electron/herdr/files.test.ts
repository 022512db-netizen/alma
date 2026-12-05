import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import { folderFromInput, listFolders, makeFolder, paneFilePath, windowsDrives, withTypedFolder, wslGuestFolder, wslHostFolder } from './files';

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

describe('folderFromInput', () => {
    it('reads a typed Windows path with either slash, and a drive alone as its top', () => {
        const home = 'C:\\Users\\me';
        const w = path.win32;
        expect(folderFromInput('', home, w)).toBe(home);
        expect(folderFromInput('~', home, w)).toBe(home);
        expect(folderFromInput('~/src', home, w)).toBe('C:\\Users\\me\\src');
        expect(folderFromInput('~\\src', home, w)).toBe('C:\\Users\\me\\src');
        expect(folderFromInput('C:/', home, w)).toBe('C:\\');
        expect(folderFromInput('C:\\', home, w)).toBe('C:\\');
        expect(folderFromInput('D:', home, w)).toBe('D:\\');
        expect(folderFromInput(' d: ', home, w)).toBe('d:\\');
        expect(folderFromInput('D:/work/app/', home, w)).toBe('D:\\work\\app');
        expect(folderFromInput('D:\\work\\..\\games', home, w)).toBe('D:\\games');
        expect(folderFromInput('work', home, w)).toBeNull();
    });

    it('leaves a drive letter alone on a Mac or Linux', () => {
        expect(folderFromInput('D:', '/home/me', path.posix)).toBeNull();
        expect(folderFromInput('~/src', '/home/me', path.posix)).toBe('/home/me/src');
    });
});

describe('withTypedFolder', () => {
    it('gives herdr the folder as this computer names it', () => {
        const w = path.win32;
        const home = 'C:\\Users\\me';
        expect(withTypedFolder('workspace.create', { cwd: 'D:', label: 'x' }, home, w)).toEqual({ cwd: 'D:\\', label: 'x' });
        expect(withTypedFolder('workspace.create', { cwd: 'C:/src/app' }, home, w)).toEqual({ cwd: 'C:\\src\\app' });
        expect(withTypedFolder('tab.create', { cwd: '~/src', workspace_id: 'w1' }, home, w)).toEqual({ cwd: 'C:\\Users\\me\\src', workspace_id: 'w1' });
        expect(withTypedFolder('workspace.create', { cwd: '~/src' }, '/home/me', path.posix)).toEqual({ cwd: '/home/me/src' });
    });

    it('passes on what it cannot read, and other methods untouched', () => {
        const w = path.win32;
        const keep = { cwd: 'relative/dir' };
        expect(withTypedFolder('workspace.create', keep, 'C:\\Users\\me', w)).toBe(keep);
        const blank = { cwd: '  ' };
        expect(withTypedFolder('workspace.create', blank, 'C:\\Users\\me', w)).toBe(blank);
        expect(withTypedFolder('workspace.create', {}, 'C:\\Users\\me', w)).toEqual({});
        const other = { cwd: '~/x' };
        expect(withTypedFolder('pane.send_text', other, '/home/me', path.posix)).toBe(other);
        expect(withTypedFolder('workspace.create', null, '/home/me', path.posix)).toBeNull();
    });
});

describe('WSL folders on Windows (Discord: -。-)', () => {
    const there = new Set(['\\\\wsl.localhost\\Debian\\home\\u\\app', '\\\\wsl$\\Ubuntu\\root']);
    const isDir = (p: string) => there.has(p);

    it('names a Linux folder by the first distro that has it', () => {
        expect(wslHostFolder('/home/u/app/', ['Ubuntu', 'Debian'], isDir)).toBe('\\\\wsl.localhost\\Debian\\home\\u\\app');
        expect(wslHostFolder('/root', ['Ubuntu'], isDir)).toBe('\\\\wsl$\\Ubuntu\\root');
        expect(wslHostFolder('/home/u/gone', ['Ubuntu', 'Debian'], isDir)).toBeNull();
        expect(wslHostFolder('C:\\work', ['Ubuntu'], isDir)).toBeNull();
        expect(wslHostFolder('\\\\server\\share', ['Ubuntu'], isDir)).toBeNull();
        expect(wslHostFolder('//server/share', ['Ubuntu'], isDir)).toBeNull();
    });

    it('tells the distro and its folder from a WSL folder as Windows names it (Discord: jym)', () => {
        expect(wslGuestFolder('\\\\wsl.localhost\\Ubuntu-24.04\\home\\u\\app\\')).toEqual({ distro: 'Ubuntu-24.04', posix: '/home/u/app' });
        expect(wslGuestFolder('//wsl$/Debian/srv')).toEqual({ distro: 'Debian', posix: '/srv' });
        expect(wslGuestFolder('\\\\WSL.LOCALHOST\\Ubuntu')).toEqual({ distro: 'Ubuntu', posix: '/' });
        expect(wslGuestFolder('\\\\server\\share')).toBeNull();
        expect(wslGuestFolder('C:\\work')).toBeNull();
        expect(wslGuestFolder('/home/u')).toBeNull();
    });

    it('opens a new workspace or tab typed as a WSL folder there, not as C:\\home', () => {
        const w = path.win32;
        const wsl = (p: string) => wslHostFolder(p, ['Ubuntu', 'Debian'], isDir);
        expect(withTypedFolder('workspace.create', { cwd: '/home/u/app', label: 'app' }, 'C:\\Users\\me', w, wsl)).toEqual({
            cwd: '\\\\wsl.localhost\\Debian\\home\\u\\app',
            label: 'app',
        });
        // Not in any distro: read as before (C:\\work on Windows).
        expect(withTypedFolder('tab.create', { cwd: '/work' }, 'C:\\Users\\me', w, wsl)).toEqual({
            cwd: folderFromInput('/work', 'C:\\Users\\me', w),
        });
        // Not on Windows: a Linux folder is this computer's own.
        expect(withTypedFolder('workspace.create', { cwd: '/home/u/app' }, '/home/u', path.posix, wsl)).toEqual({ cwd: '/home/u/app' });
    });
});

describe('windowsDrives', () => {
    it('lists the drives that answer, and leaves out one that does not answer in time', async () => {
        const drives = await windowsDrives(root => {
            if (root === 'C:\\' || root === 'D:\\') return Promise.resolve();
            if (root === 'Z:\\') return new Promise(() => {}); // a network drive that is away
            return Promise.reject(Object.assign(new Error('ENOENT'), { code: 'ENOENT' }));
        });
        expect(drives).toEqual(['C:\\', 'D:\\']);
    });
});

describe.runIf(process.platform === 'win32')('listFolders on Windows', () => {
    it('lists a drive typed with either slash, a drive alone, and the drives', async () => {
        const sys = (process.env.SystemDrive || 'C:').toUpperCase();
        for (const typed of [`${sys}/`, `${sys}\\`, sys]) {
            const l = await listFolders(typed);
            expect(l.path.toUpperCase()).toBe(`${sys}\\`);
            expect(l.parent).toBeNull();
            expect(l.dirs).toContain('Windows');
            expect(l.dirs).not.toContain('$Recycle.Bin');
            expect(l.dirs).not.toContain('System Volume Information');
        }
        const l = await listFolders('');
        expect(l.drives).toContain(`${sys}\\`);
        // The old names kept as junctions into the profile's AppData are left out.
        expect(l.dirs).not.toContain('Application Data');
        expect(l.dirs).not.toContain('NetHood');
        expect(l.dirs).toContain('AppData');
        expect((await listFolders('', { hidden: true })).dirs).toContain('Application Data');
    });

    it("leaves out a junction into the folder's AppData, not a link to a sibling or one that leads out", async () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-jx-'));
        const out = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-jx-out-'));
        try {
            fs.mkdirSync(path.join(dir, 'AppData', 'Roaming'), { recursive: true });
            fs.symlinkSync(path.join(dir, 'AppData', 'Roaming'), path.join(dir, 'Application Data'), 'junction');
            fs.symlinkSync(out, path.join(dir, 'work'), 'junction');
            fs.mkdirSync(path.join(dir, 'Docs'));
            fs.symlinkSync(path.join(dir, 'Docs'), path.join(dir, 'docs-link'), 'junction');
            expect((await listFolders(dir)).dirs).toEqual(['AppData', 'Docs', 'docs-link', 'work']);
            expect((await listFolders(dir, { hidden: true })).dirs).toEqual(['AppData', 'Application Data', 'Docs', 'docs-link', 'work']);
        } finally {
            fs.rmSync(dir, { recursive: true, force: true });
            fs.rmSync(out, { recursive: true, force: true });
        }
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
