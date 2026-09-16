/**
 * The bug these tests exist for: on a Windows host with a remote (WSL/SSH)
 * workspace, `Write sub/a.txt` left a zero-byte file literally named
 * `sub\a.txt` at the workspace root, beside the real `sub/a.txt`.
 *
 * The host's default `path` is win32 there, so the streaming placeholder's
 * `relativeInsideWorkspace('/home/u/ws', 'sub/a.txt')` came back as
 * `sub\a.txt`, and the daemon on the POSIX side created it as-is.
 *
 * `path` is swapped for win32 for this whole file so the host side of the
 * bug is reproduced on any developer machine.
 */
import { describe, it, expect, vi } from 'vitest';

vi.mock('path', async () => {
    const real = await vi.importActual<typeof import('path')>('path');
    return { default: { ...real.win32, posix: real.posix, win32: real.win32 } };
});

import { resolveInsideWorkspace, relativeInsideWorkspace } from './workspaceShadow';

const REMOTE_WS = '/home/sam/project';

describe('workspaceShadow on a Windows host', () => {
    it('keeps a remote (POSIX) workspace path in POSIX form', () => {
        // Exactly the reported shape: relative input, backslash output.
        expect(relativeInsideWorkspace(REMOTE_WS, 'sub/a.txt')).toBe('sub/a.txt');
        expect(relativeInsideWorkspace(REMOTE_WS, `${REMOTE_WS}/sub/a.txt`)).toBe('sub/a.txt');
        expect(resolveInsideWorkspace(REMOTE_WS, 'sub/a.txt')).toBe(`${REMOTE_WS}/sub/a.txt`);
    });

    it('still refuses an external path on a remote workspace', () => {
        expect(relativeInsideWorkspace(REMOTE_WS, '/home/sam/other/a.txt')).toBeNull();
        expect(relativeInsideWorkspace(REMOTE_WS, '../a.txt')).toBeNull();
        expect(relativeInsideWorkspace(REMOTE_WS, '/home/sam/project-other/a.txt')).toBeNull();
    });

    it('keeps win32 rules for a local Windows workspace', () => {
        const local = 'C:\\Users\\sam\\project';
        expect(relativeInsideWorkspace(local, 'sub/a.txt')).toBe('sub\\a.txt');
        expect(relativeInsideWorkspace(local, 'C:\\Users\\sam\\project\\sub\\a.txt')).toBe('sub\\a.txt');
        expect(relativeInsideWorkspace(local, 'D:\\elsewhere\\a.txt')).toBeNull();
    });
});
