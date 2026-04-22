import * as pty from 'node-pty';
import { WebSocket } from 'ws';
import { getInteractiveShell } from './shellDetector';

export interface TerminalSession {
    id: string;
    workspaceId: string;
    workspacePath: string;
    threadId: string | null;
    name: string;
    pty: pty.IPty;
    clients: Set<WebSocket>;
    createdAt: string;
    scrollbackBuffer: string;
}

const SCROLLBACK_BUFFER_MAX_SIZE = 100_000;

type TerminalDataCallback = (sessionId: string, data: string) => void;

class TerminalManager {
    private sessions = new Map<string, TerminalSession>();
    private dataCallbacks = new Set<TerminalDataCallback>();

    createSession(workspaceId: string, workspacePath: string, threadId: string | null, name?: string): string {
        const sessionId = this.generateId();
        const shell = getInteractiveShell();

        const ptyProcess = pty.spawn(shell, [], {
            name: 'xterm-256color',
            cols: 80,
            rows: 24,
            cwd: workspacePath,
            env: {
                ...process.env,
                TERM: 'xterm-256color',
            },
        });

        const session: TerminalSession = {
            id: sessionId,
            workspaceId,
            workspacePath,
            threadId: threadId ?? null,
            name: name || '',
            pty: ptyProcess,
            clients: new Set(),
            createdAt: new Date().toISOString(),
            scrollbackBuffer: '',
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
            // Notify clients
            session.clients.forEach(ws => {
                if (ws.readyState === WebSocket.OPEN) {
                    ws.send(JSON.stringify({ type: 'terminal_exit', exitCode }));
                }
            });
            this.sessions.delete(sessionId);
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

    resize(sessionId: string, cols: number, rows: number): boolean {
        const session = this.sessions.get(sessionId);
        if (session) {
            session.pty.resize(cols, rows);
            return true;
        }
        return false;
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
