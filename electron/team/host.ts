/**
 * 团队主机 member listener — a SEPARATE HTTP/WS server from the loopback API.
 *
 * The loopback server on 127.0.0.1 assumes every caller is the local user
 * and exposes everything. This listener binds 0.0.0.0 and exposes only the
 * handful of member routes below, every one of them behind a member token.
 * Keeping the two on different sockets means "reachable from the LAN" can
 * never be widened to the full API by a routing mistake.
 */
import express, { type Request, type Response, type NextFunction } from 'express';
import { createServer, type Server } from 'http';
import { WebSocketServer, WebSocket } from 'ws';
import type { TeamCore } from './core';
import * as svc from './service';

interface MemberRequest extends Request {
    member?: svc.TeamMember;
}

function bearer(req: Request): string | null {
    const h = req.headers.authorization;
    if (typeof h === 'string' && h.startsWith('Bearer ')) return h.slice(7).trim();
    return null;
}

function sendError(res: Response, err: unknown): void {
    const e = err as { message?: string; status?: number };
    res.status(typeof e.status === 'number' ? e.status : 500).json({ error: e.message ?? String(err) });
}

export class TeamHostListener {
    private server: Server | null = null;
    private wss: WebSocketServer | null = null;
    private sockets = new Map<WebSocket, svc.TeamMember>();

    constructor(
        private core: TeamCore,
        readonly port: number
    ) {}

    connectedMemberIds(): string[] {
        return Array.from(new Set(Array.from(this.sockets.values()).map(m => m.id)));
    }

    /** Drop every live socket of `memberId` (revocation takes effect now, not at the next broadcast). */
    disconnectMember(memberId: string): void {
        for (const [ws, member] of this.sockets) {
            if (member.id !== memberId) continue;
            try {
                ws.close(4001, 'revoked');
            } catch {
                /* closing */
            }
        }
    }

    broadcast(raw: string): void {
        for (const [ws, member] of this.sockets) {
            if (ws.readyState !== WebSocket.OPEN) continue;
            // A member revoked mid-session loses the stream immediately.
            if (!svc.getMember(member.id) || svc.getMember(member.id)?.status !== 'active') {
                ws.close(4001, 'revoked');
                continue;
            }
            try {
                ws.send(raw);
            } catch {
                /* closing */
            }
        }
    }

    start(): Promise<void> {
        const app = express();
        app.disable('x-powered-by');
        app.use(express.json({ limit: '256kb' }));

        // Renderer on a member machine never calls this directly (it goes
        // through its own loopback server), but a browser-based client may.
        app.use((_req, res, next) => {
            res.setHeader('Access-Control-Allow-Origin', '*');
            res.setHeader('Access-Control-Allow-Headers', 'Authorization, Content-Type');
            res.setHeader('Access-Control-Allow-Methods', 'GET, POST, OPTIONS');
            if (_req.method === 'OPTIONS') return res.sendStatus(204);
            next();
        });

        app.get('/api/team/ping', (_req, res) => {
            res.json({ ok: true, team: this.core.hostName(), version: 1 });
        });

        app.post('/api/team/join', (req, res) => {
            try {
                const { code, name } = (req.body ?? {}) as { code?: string; name?: string };
                if (typeof code !== 'string' || !code) return res.status(400).json({ error: 'code required' });
                const { token, member } = svc.redeemInvite(code, typeof name === 'string' ? name : '');
                res.json({ token, member, teamName: this.core.hostName() });
            } catch (err) {
                sendError(res, err);
            }
        });

        const auth = (req: MemberRequest, res: Response, next: NextFunction) => {
            const member = svc.authenticateToken(bearer(req));
            if (!member) return res.status(401).json({ error: 'Unauthorized' });
            req.member = member;
            svc.touchMember(member.id);
            next();
        };

        app.get('/api/team/me', auth, (req: MemberRequest, res) => {
            res.json({ member: req.member, teamName: this.core.hostName() });
        });

        app.get('/api/team/members', auth, (_req, res) => {
            const online = new Set(this.connectedMemberIds());
            res.json({
                organizer: { id: svc.ORGANIZER_ID, name: this.core.hostName() },
                members: svc.listMembers().map(m => ({ id: m.id, name: m.name, status: m.status, online: online.has(m.id) })),
            });
        });

        app.get('/api/team/channels', auth, (_req, res) => {
            res.json({ channels: this.core.channelsView() });
        });

        // Read-only for members: their composer shows the mode and offers the
        // topics as @ candidates. Changing it is a loopback-only organizer route.
        app.get('/api/team/policy', auth, (_req, res) => {
            res.json({ policy: this.core.policy() });
        });

        app.get('/api/team/channels/:id/messages', auth, (req, res) => {
            try {
                res.json({ messages: this.core.messagesView(req.params.id) });
            } catch (err) {
                sendError(res, err);
            }
        });

        app.post('/api/team/channels/:id/submit', auth, async (req: MemberRequest, res) => {
            try {
                const { text, replyToSlotId, askTeamAlma } = (req.body ?? {}) as { text?: string; replyToSlotId?: string; askTeamAlma?: boolean };
                const result = await this.core.submit(
                    req.params.id,
                    { memberId: req.member!.id, name: req.member!.name },
                    { text: text ?? '', replyToSlotId: replyToSlotId ?? null, askTeamAlma: askTeamAlma === true }
                );
                res.json(result);
            } catch (err) {
                sendError(res, err);
            }
        });

        app.use((_req, res) => res.status(404).json({ error: 'Not found' }));

        return new Promise<void>((resolve, reject) => {
            const server = createServer(app);
            server.once('error', reject);
            server.listen(this.port, '0.0.0.0', () => {
                server.off('error', reject);
                this.server = server;
                this.wss = new WebSocketServer({ noServer: true });
                server.on('upgrade', (req, socket, head) => {
                    const url = new URL(req.url || '', 'http://team');
                    if (url.pathname !== '/ws/team') {
                        socket.destroy();
                        return;
                    }
                    const member = svc.authenticateToken(url.searchParams.get('token'));
                    if (!member) {
                        socket.write('HTTP/1.1 401 Unauthorized\r\n\r\n');
                        socket.destroy();
                        return;
                    }
                    this.wss!.handleUpgrade(req, socket, head, ws => {
                        this.sockets.set(ws, member);
                        svc.touchMember(member.id);
                        ws.on('close', () => this.sockets.delete(ws));
                        try {
                            ws.send(JSON.stringify({ type: 'team_hello', data: { member, teamName: this.core.hostName() }, team: true }));
                        } catch {
                            /* closing */
                        }
                    });
                });
                resolve();
            });
        });
    }

    stop(): Promise<void> {
        for (const ws of this.sockets.keys()) {
            try {
                ws.close(1001, 'host stopping');
            } catch {
                /* already gone */
            }
        }
        this.sockets.clear();
        this.wss?.close();
        this.wss = null;
        return new Promise(resolve => {
            if (!this.server) return resolve();
            const s = this.server;
            this.server = null;
            s.close(() => resolve());
            // Keep-alive connections would otherwise hold close() open.
            s.closeAllConnections?.();
        });
    }
}
