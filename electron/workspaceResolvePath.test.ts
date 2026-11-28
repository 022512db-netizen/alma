import { describe, expect, it } from 'vitest';
import { cleanResolvePath, resolveWorkspaceForPath, ResolvePathError, terminalCwdWithin, type ResolvePathRow } from './workspaceResolvePath';

function deps(rows: ResolvePathRow[], cdup: Record<string, string | null>, dirs: string[]) {
    const made: ResolvePathRow[] = [];
    return {
        made,
        d: {
            isDirectory: (p: string) => dirs.includes(p),
            gitCdup: async (p: string) => (p in cdup ? cdup[p] : null),
            byPath: (p: string) => [...rows, ...made].find(r => r.path === p),
            create: (data: { path: string; name: string; isTemporary: boolean; showInList: boolean }) => {
                const row = { id: `w${made.length}`, ...data };
                made.push(row);
                return row;
            },
        },
    };
}

describe('resolveWorkspaceForPath', () => {
    it('refuses what is not an absolute folder', async () => {
        expect(() => cleanResolvePath('')).toThrow(ResolvePathError);
        expect(() => cleanResolvePath('rel/x')).toThrow('path must be absolute');
        expect(() => cleanResolvePath('/a\0b')).toThrow('path is required');
        const { d } = deps([], {}, []);
        await expect(resolveWorkspaceForPath('/nope', d)).rejects.toMatchObject({ status: 404 });
    });

    it('takes the git top level, keeping the path as spelled (a symlinked ~/dev)', async () => {
        const { d, made } = deps([], { '/Users/u/dev/wt/x/src/app': '../../' }, ['/Users/u/dev/wt/x/src/app']);
        const ws = await resolveWorkspaceForPath('/Users/u/dev/wt/x/src/app/', d);
        expect(ws).toMatchObject({ path: '/Users/u/dev/wt/x', name: 'x', isTemporary: false, showInList: false });
        expect(made).toHaveLength(1);
        const again = await resolveWorkspaceForPath('/Users/u/dev/wt/x/src/app', d);
        expect(again.id).toBe(ws.id);
        expect(made).toHaveLength(1);
    });

    it('returns an existing row untouched, and a folder outside git is its own root', async () => {
        const proj = { id: 'p1', path: '/repo', showInList: true };
        const { d, made } = deps([proj], { '/repo': '' }, ['/repo', '/tmp/plain']);
        expect(await resolveWorkspaceForPath('/repo', d)).toBe(proj);
        const plain = await resolveWorkspaceForPath('/tmp/plain', d);
        expect(plain.path).toBe('/tmp/plain');
        expect(made).toHaveLength(1);
    });
});

describe('terminalCwdWithin', () => {
    const dirs = ['/r', '/r/sub', '/r/sub/deep', '/other'];
    const isDir = (p: string) => dirs.includes(p);
    it('starts in a folder inside the workspace', () => {
        expect(terminalCwdWithin('/r', '/r/sub', isDir)).toBe('/r/sub');
        expect(terminalCwdWithin('/r', '/r/sub/deep/', isDir)).toBe('/r/sub/deep');
        expect(terminalCwdWithin('/r', '/r', isDir)).toBe('/r');
    });
    it('falls back to the workspace for anything else', () => {
        expect(terminalCwdWithin('/r', undefined, isDir)).toBe('/r');
        expect(terminalCwdWithin('/r', '', isDir)).toBe('/r');
        expect(terminalCwdWithin('/r', 'sub', isDir)).toBe('/r');
        expect(terminalCwdWithin('/r', '/other', isDir)).toBe('/r');
        expect(terminalCwdWithin('/r', '/r/../other', isDir)).toBe('/r');
        expect(terminalCwdWithin('/r', '/r/gone', isDir)).toBe('/r');
        expect(terminalCwdWithin('/r', '/r/a\0b', isDir)).toBe('/r');
    });
});
