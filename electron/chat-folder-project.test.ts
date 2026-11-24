/**
 * Turn into project with another folder (Discord: Lifesign): the chat's files
 * move into the folder picked, merged without overwriting anything.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { chatFolderTargetError, freeName, moveChatFolder, SESSION_SCAFFOLD } from './chat-folder-project';

const dirs: string[] = [];
function tmp(): string {
    const d = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'alma-cfp-')));
    dirs.push(d);
    return d;
}
afterEach(() => {
    for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
});
function write(root: string, rel: string, text: string) {
    const p = path.join(root, rel);
    fs.mkdirSync(path.dirname(p), { recursive: true });
    fs.writeFileSync(p, text);
}
const read = (root: string, rel: string) => fs.readFileSync(path.join(root, rel), 'utf8');

describe('moveChatFolder', () => {
    it('moves every file of a session folder, merging and never overwriting', () => {
        const base = tmp();
        const src = path.join(base, '2026-11-24', 'pixel-garden');
        const dst = path.join(base, 'Projects', 'Garden');
        write(src, 'outputs/report.md', 'new report');
        write(src, 'work/app/index.html', '<h1>hi</h1>');
        write(src, 'notes.txt', 'root file');
        write(src, '.alma/todos-t1.md', '- [ ] x');
        fs.mkdirSync(path.join(src, 'tmp'), { recursive: true }); // empty scaffold
        write(dst, 'outputs/report.md', 'the user’s report');
        write(dst, 'README.md', 'mine');

        const r = moveChatFolder(src, dst, SESSION_SCAFFOLD);

        expect(r.left).toEqual([]);
        expect(read(dst, 'outputs/report.md')).toBe('the user’s report');
        expect(read(dst, 'outputs/report 2.md')).toBe('new report');
        expect(read(dst, 'work/app/index.html')).toBe('<h1>hi</h1>');
        expect(read(dst, 'notes.txt')).toBe('root file');
        expect(read(dst, '.alma/todos-t1.md')).toBe('- [ ] x');
        expect(read(dst, 'README.md')).toBe('mine');
        expect(fs.existsSync(path.join(dst, 'tmp'))).toBe(false);
        // The old folder is a link to the new one, so old paths still open.
        if (process.platform !== 'win32') {
            expect(fs.lstatSync(src).isSymbolicLink()).toBe(true);
            expect(read(src, 'notes.txt')).toBe('root file');
        }
    });

    it('creates the folder picked when it does not exist', () => {
        const base = tmp();
        const src = path.join(base, 'chat');
        write(src, 'outputs/a.png', 'png');
        const dst = path.join(base, 'new', 'Project');
        const r = moveChatFolder(src, dst, SESSION_SCAFFOLD);
        expect(r.moved).toBe(1);
        expect(read(dst, 'outputs/a.png')).toBe('png');
    });

    it('a file where the target has a folder gets a free name', () => {
        const base = tmp();
        const src = path.join(base, 'chat');
        const dst = path.join(base, 'proj');
        write(src, 'site', 'a file');
        write(dst, 'site/index.html', 'x');
        moveChatFolder(src, dst);
        expect(read(dst, 'site 2')).toBe('a file');
        expect(read(dst, 'site/index.html')).toBe('x');
    });

    it('does not link back from inside a project picked above the chat folder', () => {
        const base = tmp();
        const src = path.join(base, '2026-11-24', 'pixel-garden');
        write(src, 'notes.txt', 'n');
        moveChatFolder(src, base, SESSION_SCAFFOLD);
        expect(read(base, 'notes.txt')).toBe('n');
        expect(fs.lstatSync(src, { throwIfNoEntry: false })?.isSymbolicLink() ?? false).toBe(false);
    });
});

describe('freeName', () => {
    it('numbers before the extension, and after a dotfile', () => {
        const d = tmp();
        write(d, 'a.txt', '');
        write(d, 'a 2.txt', '');
        write(d, '.env', '');
        expect(path.basename(freeName(d, 'a.txt'))).toBe('a 3.txt');
        expect(path.basename(freeName(d, '.env'))).toBe('.env 2');
        expect(path.basename(freeName(d, 'b.txt'))).toBe('b.txt');
    });
});

describe('chatFolderTargetError', () => {
    it('refuses a folder inside the chat folder and a file', () => {
        const d = tmp();
        write(d, 'f', '');
        expect(chatFolderTargetError(d, path.join(d, 'outputs'))).toMatch(/outside/);
        expect(chatFolderTargetError(path.join(d, 'x'), path.join(d, 'f'))).toMatch(/not a file/);
        expect(chatFolderTargetError(path.join(d, 'x'), path.join(d, 'y'))).toBeNull();
    });
});
