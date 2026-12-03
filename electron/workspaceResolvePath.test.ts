import { describe, expect, it } from 'vitest';
import {
    cleanResolvePath,
    isWslUnc,
    parseWslList,
    posixFolder,
    remoteRowFor,
    resolveWorkspaceForPath,
    ResolvePathError,
    terminalCwdWithin,
    winLongPath,
    wslGitEnv,
    wslUncDirs,
    type ResolvePathRow,
} from './workspaceResolvePath';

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

// A herdr pane in WSL or on an SSH computer reports a POSIX folder a
// Windows host has no folder for (Discord: tovelo).
describe('a folder that is not on this computer', () => {
    const rows: ResolvePathRow[] = [
        { id: 'local', path: '/home/u/proj', remoteHostId: null },
        { id: 'wsl', path: '/home/u', remoteHostId: 'h1' },
        { id: 'deep', path: '/home/u/proj', remoteHostId: 'h1' },
        { id: 'old', path: '/srv/app', remoteHostId: 'h2', archivedAt: '2026-01-01' },
        { id: 'srv', path: '/srv', remoteHostId: 'h3' },
        { id: 'a', path: '/opt/x', remoteHostId: 'h4' },
        { id: 'b', path: '/opt/x', remoteHostId: 'h5' },
    ];

    it('is the remote workspace it is in, the deepest, on one computer only', () => {
        expect(remoteRowFor('/home/u/proj/src', rows)?.id).toBe('deep');
        expect(remoteRowFor('/home/u/other', rows)?.id).toBe('wsl');
        expect(remoteRowFor('/home/uu', rows)).toBeNull();
        expect(remoteRowFor('/srv/app/web', rows)?.id).toBe('old');
        expect(remoteRowFor('/opt/x', rows)).toBeNull();
        expect(remoteRowFor('/etc', rows)).toBeNull();
        const two = [
            { id: 'gone', path: '/w', remoteHostId: 'h1', archivedAt: '2026-01-01' },
            { id: 'here', path: '/w', remoteHostId: 'h1' },
        ];
        expect(remoteRowFor('/w', two)?.id).toBe('here');
    });

    it('resolves to that row, or to the folder inside WSL, else 404', async () => {
        const { d, made } = deps([], {}, ['\\\\wsl$\\Ubuntu\\home\\v\\proj']);
        const remote = { remoteRows: () => rows.filter(r => r.remoteHostId) };
        await expect(resolveWorkspaceForPath('/home/u/proj/src', { ...d, ...remote })).resolves.toMatchObject({ id: 'deep' });
        const wsl = { wslDirs: (p: string) => wslUncDirs(p, ['Ubuntu']) };
        const ws = await resolveWorkspaceForPath('/home/v/proj', { ...d, ...wsl });
        expect(ws.path).toBe('\\\\wsl$\\Ubuntu\\home\\v\\proj');
        expect(made).toHaveLength(1);
        await expect(resolveWorkspaceForPath('/home/w', { ...d, ...remote, ...wsl })).rejects.toMatchObject({ status: 404 });
    });

    it('reads Windows paths and wsl.exe the way Windows writes them', () => {
        expect(winLongPath('\\\\?\\UNC\\wsl.localhost\\Ubuntu\\home')).toBe('\\\\wsl.localhost\\Ubuntu\\home');
        expect(winLongPath('\\\\?\\C:\\Users\\u')).toBe('C:\\Users\\u');
        expect(posixFolder('/home/u/proj/')).toBe('/home/u/proj');
        expect(posixFolder('C:\\x')).toBeNull();
        expect(posixFolder('//server/x')).toBeNull();
        const text = '  NAME              STATE           VERSION\r\n  magpie-fedora     Stopped         2\r\n* Ubuntu-24.04      Running         2\r\n';
        const want = ['Ubuntu-24.04', 'magpie-fedora'];
        expect(parseWslList(Buffer.concat([Buffer.from([0xff, 0xfe]), Buffer.from(text, 'utf16le')]))).toEqual(want);
        expect(parseWslList(Buffer.from(text))).toEqual(want);
        expect(parseWslList(Buffer.alloc(0))).toEqual([]);
    });

    it('lets git work in a WSL folder without touching the user config', () => {
        const [unc] = wslUncDirs('/home/u/proj', ['Ubuntu']);
        expect(unc).toBe('\\\\wsl.localhost\\Ubuntu\\home\\u\\proj');
        expect(isWslUnc(unc)).toBe(true);
        expect(isWslUnc('\\\\server\\share')).toBe(false);
        expect(wslGitEnv('C:\\x', { A: '1' })).toEqual({ A: '1' });
        expect(wslGitEnv(unc, { GIT_CONFIG_COUNT: '2' })).toMatchObject({ GIT_CONFIG_COUNT: '3', GIT_CONFIG_KEY_2: 'safe.directory', GIT_CONFIG_VALUE_2: '*' });
    });
});
