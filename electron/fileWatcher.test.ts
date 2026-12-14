import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { buildFileTree, getFileContent, shouldIgnore } from './fileWatcher';

describe('file watcher ignore rules', () => {
    it('ignores build and VCS directories by whole segment', () => {
        expect(shouldIgnore('node_modules/x/index.js')).toBe(true);
        expect(shouldIgnore('.git/HEAD')).toBe(true);
        expect(shouldIgnore('src/.cache/a')).toBe(true);
        expect(shouldIgnore('out/main.js')).toBe(true);
        expect(shouldIgnore('packages\\app\\dist\\bundle.js')).toBe(true);
        expect(shouldIgnore('.env')).toBe(true);
    });

    it('does not drop changes whose path merely contains an ignored word', () => {
        // Each of these was silently ignored by the old substring patterns, so a
        // reply's `outputs/report.pdf` pointed at a file the tree never learned about.
        expect(shouldIgnore('outputs/report.pdf')).toBe(false);
        expect(shouldIgnore('src/about/page.tsx')).toBe(false);
        expect(shouldIgnore('src/layout/index.tsx')).toBe(false);
        expect(shouldIgnore('builder/config.ts')).toBe(false);
        expect(shouldIgnore('16.银行对账单[打印]及银行流水/2025年银行对账单（全年12个月合并版）.pdf')).toBe(false);
    });
});

describe('buildFileTree', () => {
    it('cuts the deepest level at the entry cap, not later top-level folders', async () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), 'filetree-'));
        try {
            for (const dir of ['a', 'b', 'c']) fs.mkdirSync(path.join(root, dir));
            for (let i = 0; i < 10; i++) fs.writeFileSync(path.join(root, 'a', `f${i}.txt`), '');
            fs.writeFileSync(path.join(root, 'c', 'last.txt'), '');
            fs.writeFileSync(path.join(root, 'top.txt'), '');

            const tree = await buildFileTree(root, '', { maxEntries: 6 });
            expect(tree.map(n => n.name)).toEqual(['a', 'b', 'c', 'top.txt']);
            expect(tree[0].children).toHaveLength(2);

            const full = await buildFileTree(root);
            expect(full[0].children).toHaveLength(10);
            expect(full[2].children?.map(n => n.path)).toEqual(['c/last.txt']);
        } finally {
            fs.rmSync(root, { recursive: true, force: true });
        }
    });

    // Clients find a folder by `parent.path + '/'`; Windows' path.join gave
    // `src\lib`, and every folder below the top level opened empty.
    it('joins nested paths with forward slashes on every OS', async () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), 'filetree-'));
        try {
            fs.mkdirSync(path.join(root, 'src', 'lib'), { recursive: true });
            fs.writeFileSync(path.join(root, 'src', 'lib', 'a.ts'), '');
            const tree = await buildFileTree(root);
            const src = tree.find(n => n.name === 'src');
            const lib = src?.children?.find(n => n.name === 'lib');
            expect(lib?.path).toBe('src/lib');
            expect(lib?.children?.map(n => n.path)).toEqual(['src/lib/a.ts']);
        } finally {
            fs.rmSync(root, { recursive: true, force: true });
        }
    });

    // A phone opens one folder at a time (Discord: xsw): one level, under
    // the folder asked for, paths still from the workspace's root.
    it('reads one level below a folder with maxDepth 1', async () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), 'filetree-'));
        try {
            fs.mkdirSync(path.join(root, 'src', 'lib', 'deep'), { recursive: true });
            fs.writeFileSync(path.join(root, 'src', 'lib', 'a.ts'), '');
            fs.writeFileSync(path.join(root, 'src', 'main.ts'), '');
            const top = await buildFileTree(root, '', { maxDepth: 1 });
            expect(top.map(n => n.path)).toEqual(['src']);
            expect(top[0].children).toEqual([]);
            const src = await buildFileTree(root, 'src', { maxDepth: 1 });
            expect(src.map(n => n.path)).toEqual(['src/lib', 'src/main.ts']);
            expect(src[0].children).toEqual([]);
        } finally {
            fs.rmSync(root, { recursive: true, force: true });
        }
    });
});

describe('getFileContent', () => {
    it('rejects directories and macOS .app bundles with EISDIR before reading', async () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), 'filecontent-'));
        try {
            const appDir = path.join(root, 'TailRemote.app');
            fs.mkdirSync(appDir);
            await expect(getFileContent(root, 'TailRemote.app')).rejects.toMatchObject({ code: 'EISDIR' });
            await expect(getFileContent('', appDir)).rejects.toMatchObject({ code: 'EISDIR' });
        } finally {
            fs.rmSync(root, { recursive: true, force: true });
        }
    });
});
