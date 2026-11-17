/**
 * go-bridge(terminal) — server-go/PLAN.md "B14".
 *
 * When the Go server launched this process with ALMA_GO_TERMINAL_URL, the Go
 * server owns every terminal session: the PTYs, their scrollback, their
 * sockets (/ws/terminal/:id) and exec. terminalManager is then never used
 * here. This process keeps what reads its own state:
 *
 *  - the "spec" op: a workspace's shell, env and cwd (or a remote host's
 *    `ssh -t`), computed exactly as terminalManager.createSession and
 *    node-pty did, plus exec's workspace/thread resolution and its 400/404s;
 *  - a mirror of the sessions (id → thread, workspace), fed by "created" and
 *    "ended", for the terminal_created / terminal_closed thread broadcasts
 *    and for deleteThreadCore's killSessionsByThread;
 *  - forward(): a request that still reaches one of this process's
 *    /api/terminal handlers (one Go left to Node) runs on Go's sessions.
 */
import path from 'node:path';
import type express from 'express';

export interface GoTerminalWorkspace {
    path: string;
    remoteHostId?: string | null;
}

export interface GoTerminalHost {
    getWorkspaceById(id: any): GoTerminalWorkspace | null | undefined;
    getThreadById(id: any): { workspaceId?: string | null } | null | undefined;
    buildRemoteTerminalArgs(hostId: string, workspacePath: string): { file: string; args: string[] };
    getInteractiveShell(): string;
    /** settings terminal.shell when it resolves, else getInteractiveShell: a tab a person opens. */
    getTerminalShell?(): string;
    /** terminalEnv(process.env) */
    terminalEnv(): Record<string, string | undefined>;
    broadcastThreadSync(event: string, data: unknown): void;
    platform: NodeJS.Platform;
    cwd(): string;
    home(): string | undefined;
}

export type GoTerminalPost = (body: unknown) => Promise<any>;

interface MirrorEntry {
    threadId: unknown;
    workspaceId: unknown;
}

const errorMessage = (e: unknown) => (e instanceof Error ? e.message : String(e));

export class GoTerminalBridge {
    /** Go's sessions, as far as the thread broadcasts need them. */
    readonly sessions = new Map<string, MirrorEntry>();

    constructor(
        private readonly host: GoTerminalHost,
        private readonly post: GoTerminalPost
    ) {}

    /** One op of POST /__alma_go/terminal (from the Go server). */
    handle(body: any): unknown {
        switch (body?.op) {
            case 'spec':
                return this.spec(body);
            case 'created': {
                this.sessions.set(String(body.sessionId), { threadId: body.threadId ?? null, workspaceId: body.workspaceId });
                if (body.broadcast) {
                    this.host.broadcastThreadSync('terminal_created', {
                        threadId: body.threadId,
                        workspaceId: body.workspaceId,
                        sessionId: body.sessionId,
                        name: body.name ?? null,
                        remote: Boolean(body.remote),
                    });
                }
                return {};
            }
            case 'ended':
                this.ended(String(body.sessionId));
                return {};
        }
        throw new Error(`unknown terminal op ${String(body?.op)}`);
    }

    /** terminalManager.onSessionEnd's broadcast, once per session. */
    private ended(sessionId: string): void {
        const s = this.sessions.get(sessionId);
        if (!s) return;
        this.sessions.delete(sessionId);
        if (!s.threadId) return;
        this.host.broadcastThreadSync('terminal_closed', { threadId: s.threadId, workspaceId: s.workspaceId, sessionId });
    }

    private spec(body: any): unknown {
        try {
            if (body.for === 'create') {
                const workspace = this.host.getWorkspaceById(body.workspaceId);
                if (!workspace) return { notFound: true };
                return this.spawn(body.workspaceId, workspace, true);
            }
            // execTerminal without a sessionId: the workspace directly, or the
            // thread's; then the agent's shared session in it.
            let workspaceId = body.workspaceId ?? undefined;
            if (!workspaceId && body.threadId) {
                const thread = this.host.getThreadById(body.threadId);
                workspaceId = thread?.workspaceId ?? undefined;
            }
            if (!workspaceId) {
                return { status: 400, body: { error: 'Provide sessionId, workspaceId, or a threadId whose thread has a workspace' } };
            }
            const workspace = this.host.getWorkspaceById(workspaceId);
            if (!workspace) return { status: 404, body: { error: `Workspace ${workspaceId} not found` } };
            return this.spawn(workspaceId, workspace);
        } catch (error) {
            return { error: errorMessage(error) };
        }
    }

    /**
     * terminalManager.createSession's pty.spawn, after node-pty's own option
     * handling: Unix adds PWD and TERM to the env; Windows resolves the cwd.
     */
    private spawn(workspaceId: unknown, workspace: GoTerminalWorkspace, user = false) {
        const remote = workspace.remoteHostId ? this.host.buildRemoteTerminalArgs(workspace.remoteHostId, workspace.path) : undefined;
        const win = this.host.platform === 'win32';
        // A tab the user opens runs terminal.shell; exec's agent session keeps the default.
        const shell = user && this.host.getTerminalShell ? this.host.getTerminalShell() : this.host.getInteractiveShell();
        const file = (remote ? remote.file : shell) || (win ? 'cmd.exe' : 'sh');
        const args = remote ? remote.args : [];
        const env: Record<string, string | undefined> = { ...this.host.terminalEnv() };
        let cwd = (remote ? this.host.home() || this.host.cwd() : workspace.path) || this.host.cwd();
        if (win) {
            cwd = path.win32.resolve(cwd);
        } else {
            env.PWD = cwd;
            env.TERM = 'xterm-256color';
        }
        // node-pty's _parseEnv: every key, as `${key}=${value}`.
        const pairs = Object.keys(env).map(k => k + '=' + env[k]);
        return { workspaceId, remote: Boolean(workspace.remoteHostId), spec: { file, args, cwd, env: pairs } };
    }

    /**
     * terminalManager.killSessionsByThread: the thread's sessions leave the
     * mirror (and every view, through terminal_closed) now, in order, before
     * the caller's next broadcast; Go kills the processes.
     */
    killSessionsByThread(threadId: string): number {
        const ids: string[] = [];
        for (const [id, s] of this.sessions) {
            if (s.threadId === threadId) ids.push(id);
        }
        for (const id of ids) this.ended(id);
        // Go kills by its own list: a session this mirror never saw (this
        // process restarted under the Go server) goes too.
        this.post({ op: 'kill-thread', threadId }).catch(error => console.error('[Terminal] Go bridge kill failed:', error));
        return ids.length;
    }

    /** A request one of this process's /api/terminal handlers received. */
    async forward(route: string, req: express.Request, res: express.Response): Promise<void> {
        try {
            const out = await this.post({ op: 'route', route, id: req.params?.id, query: req.query, body: req.body ?? {} });
            res.status(out.status).json(out.body);
        } catch (error) {
            res.status(500).json({ error: `Terminal: ${errorMessage(error)}` });
        }
    }

    /**
     * Stands in phoneSockets for the phones' terminal sockets (they are Go's):
     * removing a paired phone closes them all, as it closes every phone socket.
     */
    phoneShim(): { close(code?: number, reason?: string): void } {
        return {
            close: (code?: number, reason?: string) => {
                this.post({ op: 'close-phones', code, reason }).catch(error => console.error('[Terminal] Go bridge close-phones failed:', error));
            },
        };
    }
}

/** POST /__alma_go/terminal: the Go server's ops (see GoTerminalBridge.handle). */
export function registerGoTerminalBridge(app: express.Express, authorized: (req: express.Request) => boolean, bridge: GoTerminalBridge): void {
    app.post('/__alma_go/terminal', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        try {
            res.json(bridge.handle(req.body));
        } catch (error) {
            res.status(400).json({ error: errorMessage(error) });
        }
    });
}
