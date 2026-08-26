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
import { resolveFileReference, looksLikeFilePath } from './fileReference';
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

    it('still resolves relative and unique-suffix references', () => {
        expect(resolveFileReference('notes.md', tree, WS)?.relPath).toBe('notes.md');
        expect(resolveFileReference('report.md', tree, WS)?.relPath).toBe('outputs/report.md');
    });
});
