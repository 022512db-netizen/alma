// An agent's folder, read-only from the phone: the pane's working directory
// as herdr reports it, never a path the phone names. Links are followed
// before the check, so one pointing out of the folder leads nowhere.

import fs from 'fs';
import os from 'os';
import path from 'path';

/**
 * The real path of `rel` inside `root`, or null when it is not there or
 * lies outside it (`..`, an absolute path, a link that leads out).
 */
export function paneFilePath(root: string, rel: string): string | null {
    let realRoot: string;
    let real: string;
    try {
        realRoot = fs.realpathSync(root);
        real = fs.realpathSync(path.resolve(realRoot, rel.replace(/^\/+/, '')));
    } catch {
        return null;
    }
    if (real === realRoot) return real;
    return real.startsWith(realRoot.endsWith(path.sep) ? realRoot : realRoot + path.sep) ? real : null;
}

export interface FolderListing {
    /** The folder listed, absolute. */
    path: string;
    /** Its parent; null at the top of the disk. */
    parent: string | null;
    home: string;
    /** Its subfolders' names, sorted; hidden ones only when asked for. */
    dirs: string[];
}

/**
 * The subfolders of `dir` (absolute or `~/…`; empty means home), for
 * choosing a workspace folder from another device. Only folder names are
 * given: whoever may ask can already open a workspace in any folder.
 */
export async function listFolders(dir: string, opts: { hidden?: boolean; home?: string } = {}): Promise<FolderListing> {
    const home = opts.home ?? os.homedir();
    let p = dir.trim();
    if (p === '' || p === '~') p = home;
    else if (p.startsWith('~/') || p.startsWith('~\\')) p = path.join(home, p.slice(2));
    if (!path.isAbsolute(p)) throw Object.assign(new Error('absolute path required'), { status: 400 });
    p = path.resolve(p);
    const entries = await fs.promises.readdir(p, { withFileTypes: true });
    const dirs: string[] = [];
    await Promise.all(
        entries.map(async e => {
            if (!opts.hidden && e.name.startsWith('.')) return;
            let isDir = e.isDirectory();
            if (!isDir && e.isSymbolicLink()) {
                isDir = await fs.promises.stat(path.join(p, e.name)).then(
                    s => s.isDirectory(),
                    () => false,
                );
            }
            if (isDir) dirs.push(e.name);
        }),
    );
    dirs.sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base', numeric: true }));
    const up = path.dirname(p);
    return { path: p, parent: up === p ? null : up, home, dirs };
}

/**
 * Makes the folder `name` in `dir` (as listFolders reads it) and returns its
 * path. The name is one folder's: no separators, not `.` or `..`.
 */
export async function makeFolder(dir: string, name: string, opts: { home?: string } = {}): Promise<string> {
    const n = name.trim();
    if (!n || n === '.' || n === '..' || /[/\\\0]/.test(n)) {
        throw Object.assign(new Error('not a folder name'), { status: 400 });
    }
    const { path: parent } = await listFolders(dir, { home: opts.home, hidden: true });
    const p = path.join(parent, n);
    await fs.promises.mkdir(p);
    return p;
}
