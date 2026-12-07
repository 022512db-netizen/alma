/**
 * A project's additional folders: besides its `path` (the working directory),
 * a project may span more folders — a backend and a frontend repo, a shared
 * library, a docs folder. They live in `workspaces.additional_paths` as a JSON
 * array of absolute paths and reach the agent as additional directories:
 * the system prompt names them, Claude Code over ACP gets them as
 * `additionalDirectories`, and Bash may write inside them without asking,
 * as it may in the working directory.
 *
 * Go mirrors parseAdditionalPaths / renderProjectFolders in
 * server-go/internal/workspaces/folders.go.
 */
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Application, Request, Response } from 'express';
import { databaseService } from './database-sqlite';

/** How many additional folders a project keeps at most. */
export const MAX_ADDITIONAL_PATHS = 32;

/** The stored column as a list: [] for null, bad JSON or anything that is not a string array. */
export function parseAdditionalPaths(raw: unknown): string[] {
    if (typeof raw !== 'string' || !raw) return [];
    let v: unknown;
    try {
        v = JSON.parse(raw);
    } catch {
        return [];
    }
    if (!Array.isArray(v)) return [];
    const out: string[] = [];
    for (const p of v) if (typeof p === 'string' && p && !out.includes(p)) out.push(p);
    return out;
}

/** A workspace row's additional folders. */
export function additionalPathsOf(ws: { additionalPaths?: string | null } | null | undefined): string[] {
    return parseAdditionalPaths(ws?.additionalPaths);
}

/**
 * The additional folders of the project whose folder is `workspacePath`;
 * a worktree of a project has its project's. [] when none.
 */
export function additionalPathsForWorkspacePath(workspacePath: string): string[] {
    try {
        const ws = databaseService.getWorkspaceByPath(workspacePath);
        if (!ws) return [];
        const own = additionalPathsOf(ws);
        if (own.length || !ws.isWorktree || !ws.parentWorkspaceId) return own;
        return additionalPathsOf(databaseService.getWorkspaceById(ws.parentWorkspaceId));
    } catch {
        return [];
    }
}

function samePath(a: string, b: string, remote: boolean): boolean {
    const trim = (p: string) => (p.length > 1 ? p.replace(/[\\/]+$/, '') : p);
    if (remote) return trim(a) === trim(b);
    const x = trim(path.resolve(a));
    const y = trim(path.resolve(b));
    return process.platform === 'win32' || process.platform === 'darwin' ? x.toLowerCase() === y.toLowerCase() : x === y;
}

export type NormalizedPaths = { paths: string[] } | { error: string };

/**
 * What the user asked for, checked: absolute paths (`~` expands on this
 * computer), folders that exist here (a remote project's folders are on its
 * host, so only their form is checked), not the main folder, no repeats.
 */
export function normalizeAdditionalPaths(
    input: unknown,
    mainPath: string,
    opts: { remote?: boolean; home?: string; isDir?: (p: string) => boolean } = {}
): NormalizedPaths {
    if (!Array.isArray(input)) return { error: 'paths must be an array of folder paths' };
    const remote = opts.remote === true;
    const home = opts.home ?? os.homedir();
    const isDir =
        opts.isDir ??
        ((p: string) => {
            try {
                return fs.statSync(p).isDirectory();
            } catch {
                return false;
            }
        });
    const out: string[] = [];
    for (const raw of input) {
        if (typeof raw !== 'string') return { error: 'paths must be an array of folder paths' };
        let p = raw.trim();
        if (!p) continue;
        if (remote) {
            if (!p.startsWith('/') && !p.startsWith('~')) return { error: `Not an absolute path: ${raw}` };
            if (p.length > 1) p = p.replace(/\/+$/, '');
        } else {
            if (p === '~' || p.startsWith('~/') || p.startsWith('~\\')) p = path.join(home, p.slice(1));
            if (!path.isAbsolute(p)) return { error: `Not an absolute path: ${raw}` };
            p = path.resolve(p);
            if (!isDir(p)) return { error: `Folder not found: ${p}` };
        }
        if (samePath(p, mainPath, remote)) continue;
        if (out.some(q => samePath(q, p, remote))) continue;
        out.push(p);
    }
    if (out.length > MAX_ADDITIONAL_PATHS) return { error: `A project can have at most ${MAX_ADDITIONAL_PATHS} additional folders` };
    return { paths: out };
}

/**
 * The <project_folders> block a turn in a project with additional folders
 * carries; '' when it has none.
 */
export function renderProjectFolders(mainPath: string, additional: string[]): string {
    if (!additional.length) return '';
    return [
        '<project_folders>',
        `This project spans more than one folder. Working directory (main folder): ${mainPath}`,
        'Additional folders that are part of this project:',
        ...additional.map(p => `- ${p}`),
        'Read, search and edit files in any of these folders with absolute paths, as freely as in the working directory; run commands there with `cd <folder> && …`. Keep new files in the folder they belong to.',
        '</project_folders>',
    ].join('\n');
}

/** PUT /api/workspaces/:id/additional-paths {paths: string[]} → the updated workspace. */
export function registerProjectFolderRoutes(app: Application, broadcast?: (type: string, data: unknown) => void): void {
    app.put('/api/workspaces/:id/additional-paths', (req: Request, res: Response) => {
        try {
            const ws = databaseService.getWorkspaceById(req.params.id);
            if (!ws) return res.status(404).json({ error: 'Workspace not found' });
            const checked = normalizeAdditionalPaths((req.body as { paths?: unknown } | undefined)?.paths, ws.path, { remote: !!ws.remoteHostId });
            if ('error' in checked) return res.status(400).json({ error: checked.error });
            const updated = databaseService.updateWorkspace(ws.id, {
                additionalPaths: checked.paths.length ? JSON.stringify(checked.paths) : null,
            });
            if (!updated) return res.status(404).json({ error: 'Workspace not found' });
            res.json(updated);
            try {
                broadcast?.('workspace_updated', updated);
            } catch {
                /* best effort */
            }
        } catch (error) {
            res.status(500).json({ error: `Failed to update folders: ${error instanceof Error ? error.message : String(error)}` });
        }
    });
}
