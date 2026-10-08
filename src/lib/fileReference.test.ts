/**
 * The report these tests exist for: a blue `文件：/Users/…/xxx.md:3` in an
 * assistant reply looked like a link and did nothing when clicked.
 *
 * Two different rules were being applied to the same string. `looksLikeFilePath`
 * (the render gate) said yes, so it was painted as a reference; `resolveFileReference`
 * (the click) returned null for any absolute path outside the workspace, so the
 * click had nowhere to go. Meanwhile selectFile opens external files perfectly
 * well through its absolute-path route — the capability was there all along.
 */
import { describe, it, expect } from 'vitest';
import { resolveFileReference, looksLikeFilePath, openFileReferenceLive, publishWorkspaceFiles } from './fileReference';
import type { FileTreeNode } from '@/contexts/artifactWorkspaceContextDef';

const WS = '/Users/user/projects/test';
const tree: FileTreeNode[] = [
    { name: 'notes.md', path: 'notes.md', type: 'file' },
    { name: 'report.md', path: 'outputs/report.md', type: 'file' },
] as unknown as FileTreeNode[];

describe('resolveFileReference', () => {
    it('resolves an external absolute path instead of leaving a dead link', () => {
        const ref = resolveFileReference('/Users/user/Desktop/plan.md', tree, WS);
        expect(ref).toEqual({ relPath: '/Users/user/Desktop/plan.md', line: undefined, external: true });
    });

    it('keeps the line number on an external reference', () => {
        expect(resolveFileReference('/Users/user/Desktop/plan.md:3', tree, WS)?.line).toBe(3);
    });

    it('agrees with the render gate — whatever is painted as a link resolves', () => {
        const text = '/Users/user/Desktop/plan.md:3';
        expect(looksLikeFilePath(text)).toBe(true);
        expect(resolveFileReference(text, tree, WS)).not.toBeNull();
    });

    it('still makes a workspace path relative rather than external', () => {
        const ref = resolveFileReference(`${WS}/outputs/report.md`, tree, WS);
        expect(ref?.relPath).toBe('outputs/report.md');
        expect(ref?.external).toBeUndefined();
    });

    it('resolves an external path even before the file tree has loaded', () => {
        expect(resolveFileReference('/Users/user/Desktop/plan.md', [], WS)?.external).toBe(true);
        expect(resolveFileReference('outputs/report.md', [], WS)).toBeNull();
    });

    it('never turns the workspace root itself into a file', () => {
        expect(resolveFileReference(WS, tree, WS)).toBeNull();
    });

    it('leaves prose and code alone', () => {
        expect(resolveFileReference('/usr/bin/env', tree, WS)).toBeNull();
        expect(resolveFileReference('const x = 1', tree, WS)).toBeNull();
    });

    it('opens an external file whose name has spaces or brackets', () => {
        const win = 'C:\\Users\\user\\Documents\\书籍\\Apple Human Interface Guidelines 1987.pdf';
        expect(resolveFileReference(win, tree, WS)).toEqual({
            relPath: 'C:/Users/user/Documents/书籍/Apple Human Interface Guidelines 1987.pdf',
            line: undefined,
            external: true,
        });
        expect(resolveFileReference('/Users/user/Desktop/Q3 report (final), v2.pdf', tree, WS)?.external).toBe(true);
        expect(resolveFileReference('/Users/user/Desktop/a|b.pdf', tree, WS)).toBeNull();
    });

    it('still resolves relative and unique-suffix references', () => {
        expect(resolveFileReference('notes.md', tree, WS)?.relPath).toBe('notes.md');
        expect(resolveFileReference('report.md', tree, WS)?.relPath).toBe('outputs/report.md');
    });

    // Reported from Windows: `2025年银行对账单（全年12个月合并版）.pdf` painted as a
    // link, click did nothing. Case-insensitive file systems (Windows, macOS)
    // let the model's spelling and the on-disk name differ in case or
    // normalisation form while still naming the same file.
    it('matches a bare name ignoring case and Unicode normalisation, returning the on-disk spelling', () => {
        const disk = '16.银行对账单[打印]及银行流水/2025年银行对账单（全年12个月合并版）.PDF';
        const cjk = [{ name: 'x', path: disk, type: 'file' }] as unknown as FileTreeNode[];
        expect(resolveFileReference('2025年银行对账单（全年12个月合并版）.pdf', cjk, WS)?.relPath).toBe(disk);
        const nfd = [{ name: 'x', path: 'docs/re\u0301sume\u0301.md', type: 'file' }] as unknown as FileTreeNode[];
        expect(resolveFileReference('r\u00e9sum\u00e9.md', nfd, WS)?.relPath).toBe('docs/re\u0301sume\u0301.md');
        const both = [
            { name: 'a', path: 'a/Report.md', type: 'file' },
            { name: 'b', path: 'b/report.md', type: 'file' },
        ] as unknown as FileTreeNode[];
        expect(resolveFileReference('report.md', both, WS)?.relPath).toBe('b/report.md'); // exact wins over folded
        expect(resolveFileReference('REPORT.md', both, WS)).toBeNull(); // folded is ambiguous
    });
});

describe('openFileReferenceLive', () => {
    it('re-fetches the tree when the cached one misses, and reports a real miss', async () => {
        const opened: string[] = [];
        let reloads = 0;
        publishWorkspaceFiles(
            [],
            WS,
            p => opened.push(p),
            async () => {
                reloads++;
                return [{ name: 'r', path: 'outputs/merged.pdf', type: 'file' }] as unknown as FileTreeNode[];
            }
        );
        expect(await openFileReferenceLive('merged.pdf')).toBe('opened');
        expect(opened).toEqual(['outputs/merged.pdf']);
        expect(reloads).toBe(1);
        expect(await openFileReferenceLive('missing.pdf')).toBe('not-found');
        expect(opened).toHaveLength(1);
    });

    it('does not reload when the cached tree already resolves', async () => {
        let reloads = 0;
        publishWorkspaceFiles(
            tree,
            WS,
            () => {},
            async () => (reloads++, tree)
        );
        expect(await openFileReferenceLive('report.md')).toBe('opened');
        expect(reloads).toBe(0);
        publishWorkspaceFiles([], null, null, null);
        expect(await openFileReferenceLive('report.md')).toBe('no-workspace');
    });
});
