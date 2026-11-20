/**
 * Turn begin S3: a first turn's auto worktree (prepareTurn, "Auto-create a
 * worktree for this thread") is made by the Go server
 * (server-go/internal/threadshttp/turn_worktree.go, workspaces/autoworktree.go).
 * Node still decides whether the turn gets one.
 *
 * Wire: POST /__alma_go/turn/worktree {threadId, workspaceId, userText}
 * answers {workspacePath: string | null} — the worktree's path, or the
 * project's own when it is not a git repository or Go's attempt failed
 * (Go logs it) — or {fallback: reason}: nothing was done, the caller makes
 * the worktree itself. Go also points the thread at the new workspace,
 * broadcasts workspace_created / thread_updated, and renames the branch in
 * the background (workspace_updated).
 */

let goServer: { base: string; secret: string } | null = null;

export function useGoWorktree(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

/** The turn's workspace path after Go's auto worktree; undefined when the caller makes it itself. */
export async function createAutoWorktreeInGo(
    threadId: string,
    workspaceId: string,
    userText: string
): Promise<{ workspacePath: string | null } | undefined> {
    const server = goServer;
    if (!server) return undefined;
    let out: { workspacePath?: unknown; fallback?: unknown };
    try {
        const res = await fetch(server.base + '/__alma_go/turn/worktree', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
            body: JSON.stringify({ threadId, workspaceId, userText }),
        });
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        out = await res.json();
    } catch (error) {
        console.warn('[GoWorktree] bridge failed, creating it here:', error);
        return undefined;
    }
    if (typeof out.workspacePath === 'string' || out.workspacePath === null) return { workspacePath: out.workspacePath };
    if (out.fallback) console.log('[GoWorktree] fallback:', out.fallback);
    return undefined;
}
