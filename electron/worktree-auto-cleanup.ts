/**
 * Auto-clean worktrees (general.autoCleanupWorktrees, Off by default).
 *
 * A worktree Alma made for a chat keeps its whole build output (a Rust
 * target/, node_modules) after the chat is over. With the setting on, a
 * worktree whose chats are all archived or deleted has its folder removed:
 *
 *   - `git worktree remove` without --force, so a worktree with uncommitted
 *     or untracked changes is refused by git and stays; ignored files (the
 *     build output) go with the folder;
 *   - the branch is kept, so every commit made there is still reachable;
 *   - its chats move to the parent project, so an archived chat brought back
 *     still opens in that project rather than in no project at all;
 *   - the workspace row goes, broadcast as workspace_deleted.
 *
 * Left alone: remote worktrees, one with a chat that is not archived or is
 * generating, and one made or used within the last hour (a worktree is
 * created before its first chat points at it).
 *
 * The sweep runs a minute after start, then every 15 minutes (a pass is a few
 * queries), so turning it on works soon even when the Go server saved the
 * setting; kick() runs one at
 * once (the setting turned on). With the Go server in front (G336) Go runs
 * the sweep, so it goes on while Node is parked, and this one idles
 * (ALMA_GO_WORKTREE_CLEANUP).
 */

export const WORKTREE_CLEANUP_SETTING = 'general.autoCleanupWorktrees';
export const WORKTREE_CLEANUP_INTERVAL_MS = 15 * 60 * 1000;
const FIRST_PASS_MS = 60 * 1000;
const QUIET_MS = 60 * 60 * 1000;

export function autoCleanupWorktrees(settings: unknown): boolean {
    const general = (settings as { general?: { autoCleanupWorktrees?: unknown } } | null | undefined)?.general;
    return general?.autoCleanupWorktrees === true;
}

/** A worktree workspace as the sweep reads it (snake_case: raw SQL). */
export interface WorktreeCandidate {
    id: string;
    path: string;
    parent_workspace_id: string;
    parent_path: string | null;
    created_at: string | null;
}

export const WORKTREE_CANDIDATES_SQL = `SELECT w.id, w.path, w.parent_workspace_id, p.path AS parent_path, w.created_at
  FROM workspaces w
  LEFT JOIN workspaces p ON p.id = w.parent_workspace_id
 WHERE w.is_worktree = 1 AND w.parent_workspace_id IS NOT NULL AND w.remote_host_id IS NULL AND w.is_temporary = 0`;

export interface WorktreeThread {
    id: string;
    metadata: string | null;
    is_generating: number | null;
    updated_at: string | null;
}

export const WORKTREE_THREADS_SQL = `SELECT id, metadata, is_generating, updated_at FROM chat_threads WHERE workspace_id = ?`;

function isArchived(metadata: string | null): boolean {
    if (!metadata) return false;
    try {
        const meta = JSON.parse(metadata);
        return !!meta && typeof meta === 'object' && meta.gtdStatus === 'archived';
    } catch {
        return false;
    }
}

function recent(iso: string | null, now: number): boolean {
    if (!iso) return false;
    const t = Date.parse(iso);
    return Number.isFinite(t) && now - t < QUIET_MS;
}

/** Whether the sweep may remove this worktree's folder now. */
export function worktreeDone(ws: WorktreeCandidate, threads: WorktreeThread[], now: Date, busy?: (id: string) => boolean): boolean {
    if (!ws.parent_path || !ws.path) return false;
    const t = now.getTime();
    if (recent(ws.created_at, t)) return false;
    for (const th of threads) {
        if (!isArchived(th.metadata)) return false;
        if (th.is_generating || busy?.(th.id)) return false;
        if (recent(th.updated_at, t)) return false;
    }
    return true;
}

export interface WorktreeCleanupStore {
    candidates: () => WorktreeCandidate[];
    threads: (workspaceId: string) => WorktreeThread[];
    exists: (path: string) => boolean;
    /** `git worktree remove` (no --force) run in the parent; throws when git refuses. */
    removeWorktree: (parentPath: string, worktreePath: string) => Promise<void>;
    /** Points the workspace's chats at the parent project, then deletes the row. */
    retire: (workspaceId: string, parentId: string) => boolean;
}

/** One pass: the ids of the worktrees whose folders went. */
export async function sweepWorktrees(
    store: WorktreeCleanupStore,
    now: Date,
    opts: { busy?: (id: string) => boolean; broadcast?: (id: string) => void; log?: (msg: string) => void } = {}
): Promise<string[]> {
    const removed: string[] = [];
    for (const ws of store.candidates()) {
        if (!worktreeDone(ws, store.threads(ws.id), now, opts.busy)) continue;
        const parentPath = ws.parent_path as string;
        if (!store.exists(parentPath)) continue;
        if (store.exists(ws.path)) {
            try {
                await store.removeWorktree(parentPath, ws.path);
            } catch (error) {
                // Uncommitted or untracked changes, a lock, a submodule: git said no; keep it.
                opts.log?.(`[WorktreeCleanup] kept ${ws.path}: ${error instanceof Error ? error.message.split('\n')[0] : String(error)}`);
                continue;
            }
        }
        // Gone by hand or by the remove above: the row goes too. Threads are
        // checked again first, since a chat may have been revived meanwhile.
        if (!worktreeDone(ws, store.threads(ws.id), now, opts.busy)) continue;
        if (store.retire(ws.id, ws.parent_workspace_id)) {
            removed.push(ws.id);
            opts.broadcast?.(ws.id);
        }
    }
    return removed;
}

export class WorktreeAutoCleaner {
    private timer: NodeJS.Timeout | null = null;
    private first: NodeJS.Timeout | null = null;
    private running = false;

    constructor(
        private readonly deps: {
            enabled: () => boolean;
            store: () => WorktreeCleanupStore | null;
            busy?: (id: string) => boolean;
            broadcast: (id: string) => void;
            now?: () => Date;
        }
    ) {}

    start(): void {
        if (this.timer) return;
        this.first = setTimeout(() => void this.run(), FIRST_PASS_MS);
        this.first.unref?.();
        this.timer = setInterval(() => void this.run(), WORKTREE_CLEANUP_INTERVAL_MS);
        this.timer.unref?.();
    }

    stop(): void {
        if (this.timer) clearInterval(this.timer);
        if (this.first) clearTimeout(this.first);
        this.timer = null;
        this.first = null;
    }

    kick(): void {
        void this.run();
    }

    async run(): Promise<string[]> {
        if (this.running) return [];
        this.running = true;
        try {
            if (!this.deps.enabled()) return [];
            const store = this.deps.store();
            if (!store) return [];
            const ids = await sweepWorktrees(store, this.deps.now?.() ?? new Date(), {
                busy: this.deps.busy,
                broadcast: this.deps.broadcast,
                log: msg => console.log(msg),
            });
            if (ids.length > 0) console.log(`[WorktreeCleanup] removed ${ids.length} finished worktree(s)`);
            return ids;
        } catch (error) {
            console.error('[WorktreeCleanup] sweep failed:', error);
            return [];
        } finally {
            this.running = false;
        }
    }
}
