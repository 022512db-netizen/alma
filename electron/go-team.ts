// go-bridge(team-host, B18): when the Go server owns the team member
// listener and the team relay tunnel (ALMA_GO_TEAM_HOST_URL), these stand
// where TeamHostListener and the team MobileRelayClient stood.
//
// TeamCore still decides when to host and syncTeamRelay what the tunnel
// runs; the team tables, the routes that write them and the turn work stay
// here. Go binds the public port, holds the members' /ws/team sockets and
// sends every request it does not answer itself to a TeamHostListener in
// backend mode (127.0.0.1, secret-guarded). Broadcasts keep their order:
// one queue of bridge calls.

import type { TeamCore } from './team/core';
import { TeamHostListener, type TeamHostLike } from './team/host';
import { parseLinkStatus, STOPPED_STATUS, type GoBridgePost, type MobileRelayLinkStatus } from './go-mobile-relay';

export interface GoTeamRelayConfig {
    serverUrl: string;
    connectCode: string;
    registrationKey?: string;
    port: number;
    deviceName: string;
    logFile: string | null;
}

export interface GoTeamDeps {
    post: GoBridgePost;
    secret: string;
    /** A member's row is not active any more (host.ts broadcast's revocation check). */
    isRevoked: (memberId: string) => boolean;
    /** The listener app Go proxies to (tests swap it). */
    makeBackend?: (core: TeamCore, port: number, secret: string) => TeamHostListener;
}

export class GoTeamHost implements TeamHostLike {
    private ids: string[] = [];
    private queue: Promise<unknown> = Promise.resolve();
    private readonly backend: TeamHostListener;
    /** The Go listener generation this host started (presence from another is stale). */
    gen: number | null = null;

    constructor(
        private readonly link: GoTeamLink,
        core: TeamCore,
        readonly port: number
    ) {
        const make = link.deps.makeBackend ?? ((c, p, secret) => new TeamHostListener(c, p, { goSecret: secret }));
        this.backend = make(core, port, link.deps.secret);
    }

    async start(): Promise<void> {
        await this.backend.start();
        try {
            const out = await this.link.post({ op: 'start', port: this.port, backend: this.backend.address() });
            if (out?.ok !== true) throw new Error(typeof out?.error === 'string' ? out.error : 'Go team host did not start');
            this.ids = [];
            this.gen = typeof out.gen === 'number' ? out.gen : null;
            // A member that joined before this answer reported in already.
            const early = this.gen === null ? undefined : this.link.takeEarlyPresence(this.gen);
            if (early) this.ids = early;
        } catch (err) {
            await this.backend.stop();
            throw err;
        }
    }

    async stop(): Promise<void> {
        this.gen = null;
        this.ids = [];
        await this.enqueue({ op: 'stop' });
        await this.backend.stop();
    }

    connectedMemberIds(): string[] {
        return [...this.ids];
    }

    disconnectMember(memberId: string): void {
        void this.enqueue({ op: 'disconnect', memberId });
    }

    broadcast(raw: string): void {
        const revoke = this.ids.filter(id => this.link.deps.isRevoked(id));
        void this.enqueue({ op: 'broadcast', raw, revoke });
    }

    /** Go's member sockets changed: mirror them. */
    setPresence(ids: string[]): void {
        this.ids = [...ids];
    }

    /** Every broadcast queued so far has reached Go. */
    flushed(): Promise<void> {
        return this.queue.then(
            () => undefined,
            () => undefined
        );
    }

    private enqueue(body: Record<string, unknown>): Promise<void> {
        const run = this.queue
            .catch(() => {})
            .then(async () => {
                const out = await this.link.post(body);
                this.link.setRelayStatus(out?.relay);
            })
            .catch(err => console.warn('[Team] Go team host:', err instanceof Error ? err.message : err));
        this.queue = run;
        return run;
    }
}

export class GoTeamLink {
    private relay: MobileRelayLinkStatus = { ...STOPPED_STATUS };
    private relayPending: Promise<void> = Promise.resolve();
    /** The GoTeamHost TeamCore is hosting with, if any. */
    host: GoTeamHost | null = null;
    /** Presence from a listener whose start has not answered yet, by generation. */
    private early = new Map<number, string[]>();

    constructor(readonly deps: GoTeamDeps) {}

    post(body: unknown): Promise<any> {
        return this.deps.post(body);
    }

    /** TeamCoreDeps.createHost. */
    createHost(core: TeamCore, port: number): GoTeamHost {
        const host = new GoTeamHost(this, core, port);
        this.host = host;
        this.early.clear();
        return host;
    }

    takeEarlyPresence(gen: number): string[] | undefined {
        const ids = this.early.get(gen);
        this.early.clear();
        return ids;
    }

    relayStatus(): MobileRelayLinkStatus {
        return { ...this.relay };
    }

    setRelayStatus(raw: unknown): void {
        const status = parseLinkStatus(raw);
        if (status) this.relay = status;
    }

    /**
     * Run the tunnel in Go (null stops it). The mirror moves at once the
     * way MobileRelayClient's own state does (start dials, stop stops); Go's
     * answer and its relay-status reports refresh it.
     */
    applyRelay(config: GoTeamRelayConfig | null): Promise<void> {
        this.relay = config ? { ...STOPPED_STATUS, state: 'connecting' } : { ...STOPPED_STATUS };
        const run = this.relayPending
            .catch(() => {})
            .then(async () => {
                const out = await this.post({ op: 'relay', config });
                this.setRelayStatus(out?.relay);
            });
        this.relayPending = run;
        return run;
    }

    /** The relay apply in flight. */
    relaySettled(): Promise<void> {
        return this.relayPending.catch(() => {});
    }

    /**
     * Go's member sockets changed (`presence`): mirror them on the host
     * that started that listener, then run membersChanged — its broadcast
     * reaches Go before the answer, so a new member hears the member list
     * before its team_hello, as with TeamHostListener. A report from a
     * stopped listener still runs membersChanged, as a close after stop()
     * did here.
     */
    /**
     * Go wrote a member's profile (the listener's POST /api/team/me):
     * membersChanged, answered once its broadcast has reached Go, so the
     * member sockets hear it before the HTTP answer, as with
     * TeamHostListener.
     */
    async membersChanged(core: TeamCore | null): Promise<{ ok: true }> {
        core?.membersChanged();
        const host = this.host;
        if (host) await host.flushed();
        return { ok: true };
    }

    async presence(core: TeamCore | null, gen: unknown, ids: unknown): Promise<{ teamName: string }> {
        const host = this.host;
        const list = Array.isArray(ids) ? ids.filter((id): id is string => typeof id === 'string') : null;
        if (host && list && typeof gen === 'number') {
            if (host.gen === gen) host.setPresence(list);
            else if (host.gen === null) this.early.set(gen, list);
        }
        core?.membersChanged();
        if (host) await host.flushed();
        return { teamName: core?.hostName() ?? '' };
    }
}
