/**
 * 团队成员端 — this instance joined someone else's host.
 *
 * The renderer and the CLI never talk to the host directly; they talk to
 * this instance's own loopback server, which holds the member token and
 * relays. That keeps the token out of the renderer, keeps CORS out of the
 * picture, and means "my Alma" stays the only thing my UI is ever wired to.
 *
 * Connection is unidirectional: we dial the host, the host never dials us.
 */
import { WebSocket } from 'ws';
import * as svc from './service';

export interface TeamClientStatus {
    joined: boolean;
    hostUrl: string | null;
    memberId: string | null;
    name: string | null;
    email: string | null;
    avatar: string | null;
    teamName: string | null;
    state: 'idle' | 'connecting' | 'connected' | 'error';
    lastError: string | null;
}

export class TeamClient {
    private ws: WebSocket | null = null;
    private state: TeamClientStatus['state'] = 'idle';
    private lastError: string | null = null;
    private reconnectTimer: NodeJS.Timeout | null = null;
    private stopped = false;

    constructor(private emitLocal: (raw: string) => void) {}

    status(): TeamClientStatus {
        const m = svc.getMembership();
        return {
            joined: !!m,
            hostUrl: m?.hostUrl ?? null,
            memberId: m?.memberId ?? null,
            name: m?.name ?? null,
            email: m?.email ?? null,
            avatar: m?.avatar ?? null,
            teamName: m?.teamName ?? null,
            state: m ? this.state : 'idle',
            lastError: this.lastError,
        };
    }

    /**
     * Redeem an invite on `hostUrl`, persist the membership, start streaming.
     * The email stays on this machine; the host only ever sees its Gravatar hash.
     */
    async join(hostUrl: string, code: string, name: string, email = ''): Promise<TeamClientStatus> {
        const base = hostUrl.trim().replace(/\/+$/, '');
        if (!/^https?:\/\//.test(base)) throw Object.assign(new Error('hostUrl must start with http:// or https://'), { status: 400 });
        const avatar = svc.gravatarHash(email);
        const res = await fetch(`${base}/api/team/join`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ code, name, avatar }),
            signal: AbortSignal.timeout(15_000),
        });
        const body = (await res.json().catch(() => ({}))) as { token?: string; member?: svc.TeamMember; teamName?: string; error?: string };
        if (!res.ok || !body.token || !body.member) throw Object.assign(new Error(body.error || `Join failed (${res.status})`), { status: res.status || 502 });
        svc.setMembership({
            hostUrl: base,
            token: body.token,
            memberId: body.member.id,
            name: body.member.name,
            email: email.trim(),
            avatar,
            teamName: body.teamName ?? '',
            joinedAt: new Date().toISOString(),
        });
        this.lastError = null;
        this.connect();
        return this.status();
    }

    /** Change how this member appears to the team; the host is told the name and the hash, never the email. */
    async updateProfile(patch: { name?: string; email?: string }): Promise<TeamClientStatus> {
        const m = svc.getMembership();
        if (!m) throw Object.assign(new Error('Not a member of any team'), { status: 409 });
        const name = typeof patch.name === 'string' && patch.name.trim() ? patch.name.trim().slice(0, 64) : m.name;
        const email = typeof patch.email === 'string' ? patch.email.trim() : m.email;
        const avatar = svc.gravatarHash(email);
        const r = await this.request<{ member?: svc.TeamMember }>('POST', '/api/team/me', { name, avatar });
        svc.setMembership({ ...m, name: r.member?.name ?? name, email, avatar });
        this.emitStatus();
        return this.status();
    }

    leave(): void {
        svc.setMembership(null);
        this.disconnect();
        this.state = 'idle';
        this.emitStatus();
    }

    /** Called at startup and whenever the membership row changes. */
    sync(): void {
        if (svc.getMembership()) this.connect();
        else this.disconnect();
    }

    // ---------------------------------------------------------- HTTP relay

    async request<T>(method: 'GET' | 'POST', path: string, body?: unknown): Promise<T> {
        const m = svc.getMembership();
        if (!m) throw Object.assign(new Error('Not a member of any team'), { status: 409 });
        const res = await fetch(`${m.hostUrl}${path}`, {
            method,
            headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${m.token}` },
            body: body === undefined ? undefined : JSON.stringify(body),
            signal: AbortSignal.timeout(20_000),
        });
        const data = (await res.json().catch(() => ({}))) as T & { error?: string };
        if (!res.ok) {
            if (res.status === 401) this.noteError('Token rejected by host (revoked?)');
            throw Object.assign(new Error(data?.error || `Host returned ${res.status}`), { status: res.status });
        }
        return data;
    }

    /** Fetch a host file (channel image) as raw bytes — piped straight through to the renderer. */
    async fetchRaw(path: string): Promise<globalThis.Response> {
        const m = svc.getMembership();
        if (!m) throw Object.assign(new Error('Not a member of any team'), { status: 409 });
        const res = await fetch(`${m.hostUrl}${path}`, {
            headers: { Authorization: `Bearer ${m.token}` },
            signal: AbortSignal.timeout(30_000),
        });
        if (!res.ok) {
            if (res.status === 401) this.noteError('Token rejected by host (revoked?)');
            throw Object.assign(new Error(`Host returned ${res.status}`), { status: res.status });
        }
        return res;
    }

    // ---------------------------------------------------------- WS relay

    private connect(): void {
        const m = svc.getMembership();
        if (!m) return;
        if (this.ws && (this.ws.readyState === WebSocket.OPEN || this.ws.readyState === WebSocket.CONNECTING)) return;
        this.stopped = false;
        this.state = 'connecting';
        this.emitStatus();
        const wsUrl = `${m.hostUrl.replace(/^http/, 'ws')}/ws/team?token=${encodeURIComponent(m.token)}`;
        const ws = new WebSocket(wsUrl);
        this.ws = ws;
        ws.on('open', () => {
            this.state = 'connected';
            this.lastError = null;
            this.emitStatus();
        });
        ws.on('message', data => {
            // Already shaped by the host's TeamCore.fanOut — pass through verbatim.
            this.emitLocal(data.toString());
        });
        // A refused/dropped socket or a relay "host offline" status is retried
        // in 5s — keep it `connecting` so the UI reads "reconnecting", not a
        // raw ws message. `error` is for durable failures (rejected token,
        // revoked membership).
        let terminatedByUs = false;
        ws.on('unexpected-response', (_req, res) => {
            terminatedByUs = true;
            if (res.statusCode === 401) this.noteError('Token rejected by host (revoked?)');
            else this.noteTransient(`Host responded ${res.statusCode}`);
            ws.terminate();
        });
        ws.on('error', err => {
            // terminate() on a connecting socket emits its own error — the
            // status line above is the useful message, keep it.
            if (!terminatedByUs) this.noteTransient(err.message);
        });
        ws.on('close', (code, reason) => {
            if (this.ws === ws) this.ws = null;
            if (code === 4001) {
                this.noteError('Membership revoked');
                this.stopped = true;
            }
            if (this.state === 'connected') {
                this.state = 'connecting';
                this.emitStatus();
            }
            if (!this.stopped) this.scheduleReconnect(reason?.toString());
        });
    }

    private scheduleReconnect(_why?: string): void {
        if (this.reconnectTimer) return;
        this.reconnectTimer = setTimeout(() => {
            this.reconnectTimer = null;
            if (!this.stopped) this.connect();
        }, 5_000);
        this.reconnectTimer.unref?.();
    }

    private disconnect(): void {
        this.stopped = true;
        if (this.reconnectTimer) {
            clearTimeout(this.reconnectTimer);
            this.reconnectTimer = null;
        }
        if (this.ws) {
            try {
                this.ws.close(1000, 'leaving');
            } catch {
                /* already gone */
            }
            this.ws = null;
        }
    }

    private noteTransient(message: string): void {
        this.lastError = message;
        this.state = this.stopped ? 'error' : 'connecting';
        this.emitStatus();
    }

    private noteError(message: string): void {
        this.lastError = message;
        this.state = 'error';
        this.emitStatus();
    }

    private emitStatus(): void {
        this.emitLocal(JSON.stringify({ type: 'team_status', data: this.status(), timestamp: new Date().toISOString(), team: true }));
    }
}
