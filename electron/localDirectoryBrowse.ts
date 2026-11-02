// Folder listing on this computer, for clients that cannot open the native
// folder dialog (the phone app picking a folder for a new project). It lists
// directories only — never file names or contents — and starts at the home
// folder. Served as GET /api/fs/browse (see server.ts).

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
}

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
        parent: parent === dir ? null : parent,
        home,
        entries: names.slice(0, limit).map(name => ({ name, path: path.join(dir, name) })),
        truncated: names.length > limit,
    };
}
