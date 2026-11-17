import * as pty from 'node-pty';
import { WebSocket } from 'ws';
import { getInteractiveShell, getTerminalShell } from './shellDetector';
import { terminalEnv } from './terminalEnv';

export interface TerminalSession {
    id: string;
    workspaceId: string;
    workspacePath: string;
    threadId: string | null;
    name: string;
    pty: pty.IPty;
    clients: Set<WebSocket>;
    /** Grid each attached client asked for; the PTY runs at the smallest (tmux semantics). */
    clientSizes: Map<WebSocket, TerminalGrid>;
    createdAt: string;
    scrollbackBuffer: string;
    /** Name of the program the PTY started (the shell), for foreground(); '' when unknown (a remote ssh). */
    shellName: string;
}

const SCROLLBACK_BUFFER_MAX_SIZE = 100_000;

export interface TerminalGrid {
    cols: number;
    rows: number;
}

type TerminalDataCallback = (sessionId: string, data: string) => void;
export type TerminalEndCallback = (session: TerminalSession, reason: 'exit' | 'killed') => void;

/**
 * Strip terminal control noise (OSC title sequences, CSI color/cursor codes, keypad-mode
 * switches, stray control bytes) so the underlying text is readable/parseable. Interactive
 * themed shells (zsh + p10k + syntax highlighting) wrap everything in escapes and emit OSC
 * title updates carrying copies of the command, so naive matching fails without this.
 * Keeps tab/newline/carriage-return.
 */
/** Whole, finite, at least 2 cols x 1 row (what node-pty accepts); null otherwise. */
function normalizeGrid(cols: unknown, rows: unknown): TerminalGrid | null {
    const c = Math.floor(Number(cols));
    const r = Math.floor(Number(rows));
    if (!Number.isFinite(c) || !Number.isFinite(r) || c < 2 || r < 1) return null;
    return { cols: c, rows: r };
}

export function stripTerminalAnsi(s: string): string {
    /* eslint-disable no-control-regex */
    return s
        .replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g, '') // OSC ... (BEL | ST)
        .replace(/[\x1b\x9b][[\]()#;?]*(?:\d{1,4}(?:;\d{0,4})*)?[\dA-PR-TZcf-ntqry=><~]/g, '') // CSI
        .replace(/\x1b[=>]/g, '') // keypad application/normal mode
        .replace(/[\x00-\x08\x0b\x0c\x0e-\x1f]/g, ''); // stray control bytes
    /* eslint-enable no-control-regex */
}

class TerminalManager {
    private sessions = new Map<string, TerminalSession>();
    private dataCallbacks = new Set<TerminalDataCallback>();
    // Sessions that ended, whether the shell exited or someone killed it:
    // the server broadcasts these so every view of the thread's terminals
    // (the dock, a phone) drops the tab together.
    private endCallbacks = new Set<TerminalEndCallback>();

    createSession(workspaceId: string, workspacePath: string, threadId: string | null, name?: string, remote?: { file: string; args: string[] }): string {
        const sessionId = this.generateId();
        const shell = name === 'agent' ? getInteractiveShell() : getTerminalShell(); // terminal.shell is for the tabs a person opens

        // Remote workspaces spawn `ssh -t` under the local pty — the pty IS the
        // local tty ssh needs, so the user gets a real interactive shell on the
        // host with zero server-side setup.
        const ptyProcess = remote
            ? pty.spawn(remote.file, remote.args, {
                  name: 'xterm-256color',
                  cols: 80,
                  rows: 24,
                  cwd: process.env.HOME || process.cwd(),
                  env: terminalEnv(process.env),
              })
            : pty.spawn(shell, [], {
                  name: 'xterm-256color',
                  cols: 80,
                  rows: 24,
                  cwd: workspacePath,
                  env: terminalEnv(process.env),
              });

        const session: TerminalSession = {
            id: sessionId,
            workspaceId,
            workspacePath,
            threadId: threadId ?? null,
            name: name || '',
            pty: ptyProcess,
            clients: new Set(),
            clientSizes: new Map(),
            createdAt: new Date().toISOString(),
            scrollbackBuffer: '',
            shellName: remote ? '' : shell.split(/[\\/]/).pop() || '',
        };

        // Handle data from PTY
        ptyProcess.onData(data => {
            // Append to scrollback buffer for reconnection
            session.scrollbackBuffer += data;
            if (session.scrollbackBuffer.length > SCROLLBACK_BUFFER_MAX_SIZE) {
                session.scrollbackBuffer = session.scrollbackBuffer.slice(-SCROLLBACK_BUFFER_MAX_SIZE);
            }
            // Notify WebSocket clients
            session.clients.forEach(ws => {
                if (ws.readyState === WebSocket.OPEN) {
                    ws.send(JSON.stringify({ type: 'terminal_output', data }));
                }
            });
            // Notify callbacks
            this.dataCallbacks.forEach(cb => cb(sessionId, data));
        });

        // Handle PTY exit
        ptyProcess.onExit(({ exitCode }) => {
            console.log(`Terminal session ${sessionId} exited with code ${exitCode}`);
            // A killed session already told its clients and listeners.
            if (this.sessions.get(sessionId) !== session) return;
            // Notify clients
            session.clients.forEach(ws => {
                if (ws.readyState === WebSocket.OPEN) {
                    ws.send(JSON.stringify({ type: 'terminal_exit', exitCode }));
                }
            });
            this.sessions.delete(sessionId);
            this.notifyEnded(session, 'exit');
        });

        this.sessions.set(sessionId, session);
        console.log(`Created terminal session ${sessionId} for workspace ${workspaceId}, thread ${threadId ?? '(none)'}`);

        return sessionId;
    }

    getSession(sessionId: string): TerminalSession | undefined {
        return this.sessions.get(sessionId);
    }

    getSessionsByWorkspace(workspaceId: string): TerminalSession[] {
        return Array.from(this.sessions.values()).filter(s => s.workspaceId === workspaceId);
    }

    getSessionsByThread(threadId: string): TerminalSession[] {
        return Array.from(this.sessions.values()).filter(s => s.threadId === threadId);
    }

    killSessionsByThread(threadId: string): number {
        let count = 0;
        for (const [sessionId, session] of this.sessions) {
            if (session.threadId === threadId) {
                this.killSession(sessionId);
                count++;
            }
        }
        return count;
    }

    write(sessionId: string, data: string): boolean {
        const session = this.sessions.get(sessionId);
        if (session) {
            session.pty.write(data);
            return true;
        }
        return false;
    }

    /** Current scrollback buffer (what's visible in the sidebar terminal), newest-last. */
    getScrollback(sessionId: string): string | null {
        const session = this.sessions.get(sessionId);
        return session ? session.scrollbackBuffer : null;
    }

    /**
     * Reuse the agent's shared terminal for a thread/workspace, or create one. Reusing an
     * already-open session means the agent's commands stream into the SAME terminal the user
     * is watching in the sidebar — the whole point of making the sidebar agent-native.
     */
    getOrCreateAgentSession(workspaceId: string, workspacePath: string, threadId: string | null, remote?: { file: string; args: string[] }): string {
        const existing = (threadId ? this.getSessionsByThread(threadId) : this.getSessionsByWorkspace(workspaceId))[0];
        if (existing) return existing.id;
        return this.createSession(workspaceId, workspacePath, threadId, 'agent', remote);
    }

    /**
     * Run a command in a live pty session and wait for it to finish, returning the captured
     * output and exit code. Works by bracketing the command with unique start/end markers
     * (the end marker carries `$?`), so we can isolate this command's output from the shared
     * scrollback even though other output may interleave. POSIX shells only (bash/zsh); a
     * timeout returns whatever was captured so a hung command can't block the agent forever.
     */
    execAndWait(sessionId: string, command: string, timeoutMs = 120_000): Promise<{ output: string; exitCode: number | null; timedOut: boolean } | null> {
        const session = this.sessions.get(sessionId);
        if (!session) return Promise.resolve(null);
        const nonce = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`;
        const startMarker = `__ALMA_S_${nonce}__`;
        const endMarker = `__ALMA_E_${nonce}__`;
        // A themed shell echoes the markers more than once (colored command echo + OSC title,
        // then the real printf output). Strip ANSI/OSC noise, then match the end marker's
        // `:<code>` form — the echo has `"$?"` after the marker, so it can't collide.
        const endRe = new RegExp(`${endMarker}:(-?\\d+)`);

        return new Promise(resolve => {
            let buf = '';
            let done = false;
            const finish = (result: { output: string; exitCode: number | null; timedOut: boolean }) => {
                if (done) return;
                done = true;
                unsub();
                clearTimeout(timer);
                resolve(result);
            };
            const unsub = this.onData((sid, data) => {
                if (sid !== sessionId) return;
                buf += data;
                const clean = stripTerminalAnsi(buf).replace(/\r\n?/g, '\n');
                const endMatch = clean.match(endRe);
                if (!endMatch) return;
                // Output = lines between the start- and end-marker OUTPUT lines. Anchor the
                // start to the line that is EXACTLY the marker (printf's output), not the
                // echoed command line that merely contains it — this also drops shell-init
                // banners and wrapped command-echo fragments that precede the real output.
                const lines = clean.split('\n');
                let startIdx = lines.findIndex(l => l.trim() === startMarker);
                if (startIdx === -1) startIdx = lines.findIndex(l => l.includes(startMarker));
                const endIdx = lines.findIndex(l => l.includes(`${endMarker}:`));
                // Drop leftover marker/printf lines and prompt-only lines (powerline / box-drawing
                // / nerd-font glyphs / zsh's trailing `%`).
                const promptNoise = /^[\s%\u2500-\u257f\u2800-\u28ff\ue0a0-\ue0d7\uf000-\uf2ff]*$/;
                const output = lines
                    .slice(startIdx >= 0 ? startIdx + 1 : 0, endIdx >= 0 ? endIdx : lines.length)
                    .filter(l => !l.includes('__ALMA_') && !l.includes("printf '%s") && !promptNoise.test(l))
                    .join('\n')
                    .replace(/\n{3,}/g, '\n\n')
                    .trim();
                finish({ output, exitCode: Number(endMatch[1]), timedOut: false });
            });
            const timer = setTimeout(() => finish({ output: stripTerminalAnsi(buf).replace(/\r\n?/g, '\n'), exitCode: null, timedOut: true }), timeoutMs);
            // Everything on ONE shell line so zsh doesn't redraw its (cwd-bearing) prompt
            // between the command and the end marker — the only prompt redraw then lands AFTER
            // the end marker and is excluded. `$?` reflects the user's command (last before it).
            session.pty.write(`printf '%s\\n' ${startMarker}; ${command}; printf '%s:%s\\n' ${endMarker} "$?"\n`);
        });
    }

    /**
     * A client's request for the grid. Like tmux, the PTY runs at the
     * smallest grid any attached client asked for: a phone mirroring a Mac
     * terminal gets lines that fit its screen, the Mac's xterm follows
     * (`terminal_resize`) instead of cutting them, and when the phone
     * leaves the Mac's own size comes back. Without a client (internal
     * callers) the size is applied as asked.
     */
    resize(sessionId: string, cols: number, rows: number, ws?: WebSocket): boolean {
        const session = this.sessions.get(sessionId);
        if (!session) return false;
        const grid = normalizeGrid(cols, rows);
        if (!grid) return false;
        if (ws) session.clientSizes.set(ws, grid);
        const broadcast = this.applyEffectiveSize(session, grid);
        // The requester may fit more than the PTY runs at now (someone
        // smaller is attached): tell it, so it draws that grid rather than
        // past the PTY's edge. A broadcast already carried the same answer.
        if (ws && !broadcast && ws.readyState === WebSocket.OPEN && (session.pty.cols !== grid.cols || session.pty.rows !== grid.rows)) {
            ws.send(JSON.stringify({ type: 'terminal_resize', cols: session.pty.cols, rows: session.pty.rows }));
        }
        return true;
    }

    /** The grid the PTY currently runs at. */
    getGrid(sessionId: string): TerminalGrid | null {
        const session = this.sessions.get(sessionId);
        return session ? { cols: session.pty.cols, rows: session.pty.rows } : null;
    }

    /** The smallest grid over attached clients that reported one; null when none did. */
    private effectiveSize(session: TerminalSession): TerminalGrid | null {
        let out: TerminalGrid | null = null;
        for (const [client, size] of session.clientSizes) {
            if (!session.clients.has(client)) continue;
            out = out ? { cols: Math.min(out.cols, size.cols), rows: Math.min(out.rows, size.rows) } : { ...size };
        }
        return out;
    }

    /**
     * Runs the PTY at the effective grid (or `fallback` when no client
     * reported one) and tells every client. Returns whether it changed.
     */
    private applyEffectiveSize(session: TerminalSession, fallback?: TerminalGrid): boolean {
        const size = this.effectiveSize(session) ?? fallback;
        if (!size || (session.pty.cols === size.cols && session.pty.rows === size.rows)) return false;
        try {
            session.pty.resize(size.cols, size.rows);
        } catch (error) {
            console.warn(`Terminal ${session.id}: resize to ${size.cols}x${size.rows} failed:`, error);
            return false;
        }
        const msg = JSON.stringify({ type: 'terminal_resize', cols: size.cols, rows: size.rows });
        for (const client of session.clients) {
            if (client.readyState === WebSocket.OPEN) client.send(msg);
        }
        return true;
    }

    addClient(sessionId: string, ws: WebSocket): boolean {
        const session = this.sessions.get(sessionId);
        if (session) {
            session.clients.add(ws);
            return true;
        }
        return false;
    }

    removeClient(sessionId: string, ws: WebSocket): void {
        const session = this.sessions.get(sessionId);
        if (session) {
            session.clients.delete(ws);
            // A departing client stops holding the grid down; whoever is
            // left gets their size back (the last grid stays when nobody is).
            if (session.clientSizes.delete(ws)) this.applyEffectiveSize(session);
        }
    }

    killSession(sessionId: string): boolean {
        const session = this.sessions.get(sessionId);
        if (session) {
            session.pty.kill();
            session.clients.forEach(ws => {
                if (ws.readyState === WebSocket.OPEN) {
                    ws.send(JSON.stringify({ type: 'terminal_killed' }));
                }
            });
            this.sessions.delete(sessionId);
            console.log(`Killed terminal session ${sessionId}`);
            this.notifyEnded(session, 'killed');
            return true;
        }
        return false;
    }

    killSessionsByWorkspace(workspaceId: string): number {
        let count = 0;
        for (const [sessionId, session] of this.sessions) {
            if (session.workspaceId === workspaceId) {
                this.killSession(sessionId);
                count++;
            }
        }
        return count;
    }

    onData(callback: TerminalDataCallback): () => void {
        this.dataCallbacks.add(callback);
        return () => this.dataCallbacks.delete(callback);
    }

    /** A session is gone (shell exited or it was killed); fires once per session. */
    onSessionEnd(callback: TerminalEndCallback): () => void {
        this.endCallbacks.add(callback);
        return () => this.endCallbacks.delete(callback);
    }

    private notifyEnded(session: TerminalSession, reason: 'exit' | 'killed'): void {
        for (const cb of [...this.endCallbacks]) {
            try {
                cb(session, reason);
            } catch (e) {
                console.error('[terminal] session-end listener failed:', e);
            }
        }
    }

    /**
     * What holds the terminal: busy when the foreground program is not the
     * shell the session started (a running command, an editor, a server).
     * Undefined where node-pty cannot tell (Windows, a remote ssh shell).
     */
    foreground(session: TerminalSession): { busy: boolean; process?: string } | undefined {
        if (process.platform === 'win32' || !session.shellName) return undefined;
        let fg = '';
        try {
            fg = session.pty.process || '';
        } catch {
            return undefined;
        }
        if (!fg) return undefined;
        const name = fg.split(/[\\/]/).pop() || fg;
        return name === session.shellName ? { busy: false } : { busy: true, process: name };
    }

    getAllSessions(): TerminalSession[] {
        return Array.from(this.sessions.values());
    }

    killAll(): void {
        for (const [sessionId] of this.sessions) {
            this.killSession(sessionId);
        }
    }

    private generateId(): string {
        return `term_${Date.now()}_${Math.random().toString(36).substring(2, 9)}`;
    }
}

// Singleton instance
export const terminalManager = new TerminalManager();
