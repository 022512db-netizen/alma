// POST /api/workspaces/resolve-path: the workspace a folder on this
// computer belongs to, for a dock that is opened on a folder rather than a
// thread (a herdr chat's pane cwd on the native desktop).
//
// The folder's git top level is the workspace — a chat in a worktree
// (~/dev/wt/x) gets that worktree, not the repository it was cut from —
// or the folder itself outside git. A local row already at that path is
// returned as it is (a project, a hidden row, a worktree, an archived
// project); with none, a hidden row is made: not temporary, since deleting
// a temporary workspace removes its folder from disk, and not in the
// project list, which a chat opening its dock must not change.

import path from 'path';

export interface ResolvePathRow {
    id: string;
    path: string;
    remoteHostId?: string | null;
    showInList?: boolean | null;
    archivedAt?: string | null;
}

export interface ResolvePathDeps<W extends ResolvePathRow> {
    isDirectory(p: string): boolean;
    // `git rev-parse --show-cdup`: the way up to the top level ("" at it,
    // null outside git). Not --show-toplevel, which resolves symlinks, so a
    // chat in ~/dev/x would get /Volumes/…/dev/x and miss its project row.
    gitCdup(p: string): Promise<string | null>;
    byPath(p: string): W | undefined; // local rows only
    create(data: { path: string; name: string; isTemporary: boolean; showInList: boolean }): W;
}

export class ResolvePathError extends Error {
    constructor(
        readonly status: number,
        message: string,
    ) {
        super(message);
    }
}

export function cleanResolvePath(raw: unknown): string {
    if (typeof raw !== 'string' || raw.trim() === '' || raw.includes('\0')) {
        throw new ResolvePathError(400, 'path is required');
    }
    const p = raw.trim();
    if (!path.isAbsolute(p)) throw new ResolvePathError(400, 'path must be absolute');
    const out = path.resolve(p);
    return out.length > 1 && /[\\/]$/.test(out) && !/^[A-Za-z]:[\\/]$/.test(out) ? out.slice(0, -1) : out;
}

export async function resolveWorkspaceForPath<W extends ResolvePathRow>(raw: unknown, deps: ResolvePathDeps<W>): Promise<W> {
    const dir = cleanResolvePath(raw);
    if (!deps.isDirectory(dir)) throw new ResolvePathError(404, 'Folder not found');
    let root = dir;
    const up = await deps.gitCdup(dir).catch(() => null);
    if (up != null && up.trim() !== '') root = path.resolve(dir, up.trim());
    const existing = deps.byPath(root);
    if (existing) return existing;
    return deps.create({ path: root, name: path.basename(root) || root, isTemporary: false, showInList: false });
}

// terminalCwdWithin is where a terminal of the workspace at root starts:
// `cwd` when it is root or a folder inside it (a herdr chat's pane may run
// in a subfolder of its repository), else root.
export function terminalCwdWithin(root: string, raw: unknown, isDirectory: (p: string) => boolean): string {
    if (typeof raw !== 'string' || raw.trim() === '' || raw.includes('\0') || !path.isAbsolute(raw.trim())) return root;
    const p = path.resolve(raw.trim());
    const rel = path.relative(path.resolve(root), p);
    if (rel === '..' || rel.startsWith('..' + path.sep) || path.isAbsolute(rel)) return root;
    return isDirectory(p) ? p : root;
}
