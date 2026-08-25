/**
 * The bug these tests exist for: a single Write to an absolute path OUTSIDE
 * the workspace also produced
 *
 *   <workspace>/Users/user/alma-shadow-origin-probe-.../write-probe.txt   (0 bytes)
 *
 * created ~650ms BEFORE the real file, by the streaming placeholder step.
 * `path.join(root, '/Users/user/x')` returns `<root>/Users/user/x`, so the
 * containment check downstream passed — the folded path really was inside the
 * workspace. The shadow tree was then indexed as real, and turned up in file
 * search and the `@` picker as directories and empty files the user never made.
 */
import { describe, it, expect } from 'vitest';
import path from 'path';
import { resolveInsideWorkspace, isInsideWorkspace, relativeInsideWorkspace, isShadowRootName } from './workspaceShadow';

const WS = '/Users/user/alma/alma-learning';

describe('resolveInsideWorkspace', () => {
    it('refuses an external absolute path instead of folding it into the workspace', () => {
        const external = '/Users/user/alma-shadow-origin-probe-20260825-a/write-probe.txt';
        expect(resolveInsideWorkspace(WS, external)).toBeNull();
        // The exact shape the bug produced must not be reachable.
        expect(path.join(WS, external)).toBe(`${WS}${external}`);
    });

    it('resolves relative paths against the workspace', () => {
        expect(resolveInsideWorkspace(WS, 'src/a.ts')).toBe(`${WS}/src/a.ts`);
    });

    it('accepts an absolute path that really is inside', () => {
        expect(resolveInsideWorkspace(WS, `${WS}/src/a.ts`)).toBe(`${WS}/src/a.ts`);
    });

    it('rejects traversal that escapes through ..', () => {
        expect(resolveInsideWorkspace(WS, '../sibling/a.ts')).toBeNull();
        expect(resolveInsideWorkspace(WS, 'src/../../a.ts')).toBeNull();
    });

    it('does not treat a sibling with a shared prefix as inside', () => {
        expect(resolveInsideWorkspace('/ws', '/ws-other/f.txt')).toBeNull();
        expect(isInsideWorkspace('/ws', '/ws-other/f.txt')).toBe(false);
    });

    it('treats the workspace root itself as inside', () => {
        expect(resolveInsideWorkspace(WS, WS)).toBe(WS);
    });
});

describe('relativeInsideWorkspace', () => {
    it('replaces the startsWith + slice idiom, including its sibling bug', () => {
        expect(relativeInsideWorkspace('/ws', '/ws/src/a.ts')).toBe('src/a.ts');
        // startsWith('/ws') was true here, and slice() produced '-other/f.txt'.
        expect(relativeInsideWorkspace('/ws', '/ws-other/f.txt')).toBeNull();
    });

    it('reports nothing for the path that caused the shadow', () => {
        expect(relativeInsideWorkspace(WS, '/Users/user/alma-shadow-origin-probe-20260825-a/write-probe.txt')).toBeNull();
    });
});

describe('isShadowRootName', () => {
    it('recognises a filesystem-root mirror sitting at the workspace root', () => {
        expect(isShadowRootName('Users', 0)).toBe(true);
        expect(isShadowRootName('private', 0)).toBe(true);
        expect(isShadowRootName('home', 0)).toBe(true);
    });

    it('leaves ordinary project directories alone', () => {
        expect(isShadowRootName('src', 0)).toBe(false);
        expect(isShadowRootName('utils', 0)).toBe(false);
    });

    it('only applies at the workspace root — a nested var/ is just a directory', () => {
        expect(isShadowRootName('var', 0)).toBe(true);
        expect(isShadowRootName('var', 1)).toBe(false);
    });
});
