// Folder listing on this computer, for clients that cannot open the native
// folder dialog (the phone app picking a folder for a new project). It lists
// directories only — never file names or contents — and starts at the home
// folder. Served as GET /api/fs/browse (see server.ts).
//
// On Windows the disks have no common root: above a drive root (C:\) comes
// THIS_PC, a listing of the drive roots, so a picker can walk up from C:\
// and over to D:\. It is a place to pass through, not a folder to pick
// (`drives: true`).

import fs from 'fs';
import os from 'os';
import path from 'path';

export interface LocalDirEntry {
    name: string;
    path: string;
}

export interface LocalBrowseResult {
    /** The folder listed, absolute and resolved. */
    path: string;
    /** Its parent, or null at a filesystem root. */
    parent: string | null;
    /** The user's home folder, for a "Home" shortcut. */
    home: string;
    entries: LocalDirEntry[];
    /** True when the folder had more subfolders than are returned. */
    truncated: boolean;
    /** True for THIS_PC, the list of drives: not a folder to pick. */
    drives?: boolean;
}

/** The path of the drives list above Windows drive roots. */
export const THIS_PC = 'This PC';

export class LocalBrowseError extends Error {
    constructor(
        readonly status: number,
        message: string,
        readonly code?: string
    ) {
        super(message);
    }
}

export interface BrowseOptions {
    /** Include folders whose names start with a dot. */
    showHidden?: boolean;
    /** Override the home folder (tests). */
    homeDir?: string;
    /** Cap on returned entries (a relay round trip should stay small). */
    limit?: number;
    /** Override the platform (tests). */
    platform?: NodeJS.Platform;
    /** Override the drive roots found on Windows (tests). */
    listDrives?: () => Promise<string[]>;
}

/** The drive roots that answer, `C:\` to `Z:\` (A: and B: are floppies, never probed). */
export async function listWindowsDrives(): Promise<string[]> {
    const letters = 'CDEFGHIJKLMNOPQRSTUVWXYZ'.split('');
    const found = await Promise.all(
        letters.map(async l => {
            const root = `${l}:\\`;
            try {
                return (await fs.promises.stat(root)).isDirectory() ? root : null;
            } catch {
                // No such drive, or one with nothing in it (an empty card reader).
                return null;
            }
        })
    );
    return found.filter((r): r is string => r !== null);
}

function isWindowsDriveRoot(dir: string): boolean {
    return /^[A-Za-z]:\\$/.test(dir);
}

const DEFAULT_LIMIT = 2000;

/** Turn the requested path into an absolute one: empty means home, `~` expands, relative paths are taken from home. */
export function resolveBrowsePath(target: string | undefined, home: string): string {
    const raw = (target ?? '').trim();
    if (!raw || raw === '~') return home;
    if (raw.startsWith('~/') || raw.startsWith('~\\')) return path.resolve(home, raw.slice(2));
    return path.resolve(home, raw);
}

function errorFor(err: unknown, target: string): LocalBrowseError {
    const code = (err as NodeJS.ErrnoException)?.code;
    switch (code) {
        case 'ENOENT':
            return new LocalBrowseError(404, `Folder not found: ${target}`, code);
        case 'EACCES':
        case 'EPERM':
            return new LocalBrowseError(403, `No permission to read: ${target}`, code);
        case 'ENOTDIR':
            return new LocalBrowseError(400, `Not a folder: ${target}`, code);
        default:
            return new LocalBrowseError(500, err instanceof Error ? err.message : String(err), code);
    }
}

export async function browseLocalDirectory(target: string | undefined, options: BrowseOptions = {}): Promise<LocalBrowseResult> {
    const home = options.homeDir ?? os.homedir();
    const limit = options.limit ?? DEFAULT_LIMIT;
    const windows = (options.platform ?? process.platform) === 'win32';
    if (windows && (target ?? '').trim() === THIS_PC) {
        const roots = await (options.listDrives ?? listWindowsDrives)();
        return {
            path: THIS_PC,
            parent: null,
            home,
            entries: roots.map(r => ({ name: r.replace(/\\$/, ''), path: r })),
            truncated: false,
            drives: true,
        };
    }
    const dir = resolveBrowsePath(target, home);

    let dirents: fs.Dirent[];
    try {
        const stat = await fs.promises.stat(dir);
        if (!stat.isDirectory()) throw Object.assign(new Error('not a directory'), { code: 'ENOTDIR' });
        dirents = await fs.promises.readdir(dir, { withFileTypes: true });
    } catch (err) {
        throw errorFor(err, dir);
    }

    const names: string[] = [];
    for (const d of dirents) {
        if (!options.showHidden && d.name.startsWith('.')) continue;
        if (d.isDirectory()) {
            names.push(d.name);
        } else if (d.isSymbolicLink()) {
            // A link to a folder is a folder to the reader; a broken one is skipped.
            try {
                if ((await fs.promises.stat(path.join(dir, d.name))).isDirectory()) names.push(d.name);
            } catch {
                // Broken link: not a folder.
            }
        }
    }
    names.sort((a, b) => a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' }));

    const parent = path.dirname(dir);
    return {
        path: dir,
        parent: parent !== dir ? parent : windows && isWindowsDriveRoot(dir) ? THIS_PC : null,
        home,
        entries: names.slice(0, limit).map(name => ({ name, path: path.join(dir, name) })),
        truncated: names.length > limit,
    };
}

/**
 * A new, empty folder `name` inside `parent` (a phone picking a folder for a
 * new workspace may want one that does not exist yet). One level only: the
 * name may not hold a separator, and the parent must already be there.
 * Served as POST /api/fs/mkdir (see server.ts).
 */
export async function createLocalDirectory(
    parent: string | undefined,
    name: string,
    options: { homeDir?: string; platform?: NodeJS.Platform } = {}
): Promise<{ path: string }> {
    const home = options.homeDir ?? os.homedir();
    const platform = options.platform ?? process.platform;
    const trimmed = (name ?? '').trim();
    if (!trimmed) throw new LocalBrowseError(400, 'A folder name is required.', 'EINVAL');
    const bad = platform === 'win32' ? /[\\/:*?"<>|\0]/ : /[/\0]/;
    if (trimmed === '.' || trimmed === '..' || bad.test(trimmed) || Buffer.byteLength(trimmed) > 255) {
        throw new LocalBrowseError(400, `Not a valid folder name: ${trimmed}`, 'EINVAL');
    }
    if (parent === THIS_PC) throw new LocalBrowseError(400, 'Choose a drive or a folder in it.', 'EINVAL');
    const dir = resolveBrowsePath(parent, home);
    const target = path.join(dir, trimmed);
    try {
        const st = await fs.promises.stat(dir);
        if (!st.isDirectory()) throw new LocalBrowseError(400, `Not a folder: ${dir}`, 'ENOTDIR');
        await fs.promises.mkdir(target);
    } catch (err) {
        if (err instanceof LocalBrowseError) throw err;
        const code = (err as NodeJS.ErrnoException)?.code;
        if (code === 'EEXIST') throw new LocalBrowseError(409, `Already exists: ${trimmed}`, code);
        if (code === 'EACCES' || code === 'EPERM') throw new LocalBrowseError(403, `No permission to create a folder in: ${dir}`, code);
        throw errorFor(err, dir);
    }
    return { path: target };
}
