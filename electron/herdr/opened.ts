/**
 * The workspaces `alma herdr new` opened itself (it found none for the
 * folder), so `alma herdr close` may close the workspace along with its
 * last chat, and never one the user had open already. A bare array of
 * workspace ids in <DataDir>/herdr/opened-workspaces.json; the Go server's
 * task route (server-go/internal/herdr/task.go) adds to the same file.
 */
import fs from 'fs';
import path from 'path';

/** At most this many ids are kept: the oldest go first. */
const MAX = 200;

export function readOpened(file: string): string[] {
    try {
        const v = JSON.parse(fs.readFileSync(file, 'utf8')) as unknown;
        return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string' && x !== '') : [];
    } catch {
        return [];
    }
}

function write(file: string, ids: string[]): void {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    const tmp = `${file}.${process.pid}.tmp`;
    fs.writeFileSync(tmp, JSON.stringify(ids));
    fs.renameSync(tmp, file);
}

export function markOpened(file: string, workspaceId: string): void {
    if (!workspaceId) return;
    const ids = readOpened(file).filter(x => x !== workspaceId);
    ids.push(workspaceId);
    write(file, ids.slice(-MAX));
}

export function forgetOpened(file: string, workspaceId: string): void {
    const ids = readOpened(file);
    if (ids.includes(workspaceId)) write(file, ids.filter(x => x !== workspaceId));
}
