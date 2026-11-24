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
import { getProxyNodeAgent } from '../network';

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

/**
 * Node's fetch reports every transport failure as a bare "fetch failed" and
 * hides the reason in `cause`. Members see this string, so say what broke:
 * DNS, a refused port, a bad certificate, a timeout.
 */
export function describeFetchError(err: unknown): string {
    const e = err as { name?: string; message?: string; cause?: unknown };
    if (e?.name === 'TimeoutError' || e?.name === 'AbortError') return 'timed out';
    const message = e?.message ?? String(err);
    if (message !== 'fetch failed') return message;
    const cause = e.cause as { code?: string; message?: string; errors?: Array<{ code?: string; message?: string }> } | undefined;
    const first = cause?.errors?.[0];
    const detail = cause?.code ?? first?.code ?? cause?.message ?? first?.message;
    return detail ? `${message} (${detail})` : message;
}

/** Invite rejections the host itself pronounced — a second address would only repeat them. */
const DEFINITIVE_STATUSES = new Set([400, 401, 403, 409]);

function isPrivateHost(hostUrl: string): boolean {
    try {
        const h = new URL(hostUrl).hostname;
        return h === 'localhost' || /^(127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|\[?::1\]?$|\[?fe80:)/i.test(h);
    } catch {
        return false;
    }
}

/** The configured proxy applies to the public relay, never to a host on this LAN. */
function wsOptionsFor(hostUrl: string): { agent?: import('http').Agent } {
    if (isPrivateHost(hostUrl)) return {};
    const agent = getProxyNodeAgent(hostUrl);
    return agent ? { agent } : {};
}

/** What this instance does with the team beyond relaying it to its own UI. */
export interface TeamClientHooks {
    /** Every host event, already parsed — the same stream the renderer gets. */
    onEvent?: (type: string, data: unknown) => void;
    /** The socket is up (startup or reconnect): time to catch up on what was missed. */
    onConnected?: () => void;
    /** Membership dropped on purpose (`leave`). */
    onLeft?: () => void;
}

export class TeamClient {
    private ws: WebSocket | null = null;
    private state: TeamClientStatus['state'] = 'idle';
    private lastError: string | null = null;
    private reconnectTimer: NodeJS.Timeout | null = null;
    private stopped = false;

    constructor(
        private emitLocal: (raw: string) => void,
        private hooks: TeamClientHooks = {}
    ) {}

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
     * `fallbacks` are the host's LAN addresses from the invite link: tried in
     * turn when the relay can't be reached from here, so two machines on one
     * network still find each other. The email stays on this machine; the host
     * only ever sees its Gravatar hash.
     */
    async join(hostUrl: string, code: string, name: string, email = '', fallbacks: string[] = []): Promise<TeamClientStatus> {
        const normalize = (u: string) => u.trim().replace(/\/+$/, '');
        const base = normalize(hostUrl);
        if (!/^https?:\/\//.test(base)) throw Object.assign(new Error('hostUrl must start with http:// or https://'), { status: 400 });
        const avatar = svc.gravatarHash(email);
        const candidates = [base, ...fallbacks.map(normalize).filter(u => /^https?:\/\//.test(u) && u !== base)];
        const failures: string[] = [];
        let redeemed: { url: string; token: string; member: svc.TeamMember; teamName: string } | null = null;
        for (const url of candidates) {
            try {
                const body = await this.redeem(url, code, name, avatar, url === base ? 15_000 : 6_000);
                redeemed = { url, ...body };
                break;
            } catch (err) {
                const status = (err as { status?: number }).status;
                if (typeof status === 'number' && DEFINITIVE_STATUSES.has(status)) throw err;
                failures.push(`${url}: ${describeFetchError(err)}`);
                console.warn(`[Team] join via ${url} failed: ${describeFetchError(err)}`);
            }
        }
        if (!redeemed) {
            const detail = failures.join('; ');
            throw Object.assign(
                new Error(candidates.length > 1 ? `Couldn't reach the host at any address — ${detail}` : `Couldn't reach the host — ${detail}`),
                {
                    status: 502,
                }
            );
        }
        svc.setMembership({
            hostUrl: redeemed.url,
            token: redeemed.token,
            memberId: redeemed.member.id,
            name: redeemed.member.name,
            email: email.trim(),
            avatar,
            teamName: redeemed.teamName,
            joinedAt: new Date().toISOString(),
        });
        this.lastError = null;
        this.connect();
        return this.status();
    }

    private async redeem(
        base: string,
        code: string,
        name: string,
        avatar: string | null,
        timeoutMs: number
    ): Promise<{ token: string; member: svc.TeamMember; teamName: string }> {
        const res = await fetch(`${base}/api/team/join`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ code, name, avatar }),
            signal: AbortSignal.timeout(timeoutMs),
        });
        const body = (await res.json().catch(() => ({}))) as { token?: string; member?: svc.TeamMember; teamName?: string; error?: string };
        if (!res.ok || !body.token || !body.member) throw Object.assign(new Error(body.error || `Join failed (${res.status})`), { status: res.status || 502 });
        return { token: body.token, member: body.member, teamName: body.teamName ?? '' };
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
        this.hooks.onLeft?.();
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
        }).catch(err => {
            throw Object.assign(new Error(`Host unreachable — ${describeFetchError(err)}`), { status: 502 });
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
        }).catch(err => {
            throw Object.assign(new Error(`Host unreachable — ${describeFetchError(err)}`), { status: 502 });
        });
        if (!res.ok) {
            if (res.status === 401) this.noteError('Token rejected by host (revoked?)');
            throw Object.assign(new Error(`Host returned ${res.status}`), { status: res.status });
        }
        return res;
    }

    // ---------------------------------------------------------- WS relay

    /** The host renamed the team: its hello and member-list broadcasts carry the current name. */
    private noteTeamName(name: unknown): void {
        const m = svc.getMembership();
        if (!m || typeof name !== 'string' || !name || name === m.teamName) return;
        svc.setMembership({ ...m, teamName: name });
        this.emitStatus();
    }

    private connect(): void {
        const m = svc.getMembership();
        if (!m) return;
        if (this.ws && (this.ws.readyState === WebSocket.OPEN || this.ws.readyState === WebSocket.CONNECTING)) return;
        this.stopped = false;
        this.state = 'connecting';
        this.emitStatus();
        const wsUrl = `${m.hostUrl.replace(/^http/, 'ws')}/ws/team?token=${encodeURIComponent(m.token)}`;
        const ws = new WebSocket(wsUrl, wsOptionsFor(m.hostUrl));
        this.ws = ws;
        ws.on('open', () => {
            this.state = 'connected';
            this.lastError = null;
            this.emitStatus();
            this.hooks.onConnected?.();
        });
        ws.on('message', data => {
            // Already shaped by the host's TeamCore.fanOut — pass through verbatim.
            const raw = data.toString();
            this.emitLocal(raw);
            try {
                const parsed = JSON.parse(raw) as { type?: unknown; data?: unknown };
                if (parsed?.type === 'team_hello' || parsed?.type === 'team_members_changed') this.noteTeamName((parsed.data as { teamName?: unknown } | null)?.teamName);
                if (!this.hooks.onEvent) return;
                if (typeof parsed?.type === 'string') this.hooks.onEvent(parsed.type, parsed.data);
            } catch (err) {
                console.warn('[Team] member hook failed:', err instanceof Error ? err.message : err);
            }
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
