// go-bridge(mobile-relay, B17): when the Go server owns the relay connection
// (ALMA_GO_MOBILE_RELAY_URL), this stands where MobileRelayClient stood.
// syncMobileRelayFromSettings still decides what runs and hands the config
// over (`apply`); the socket, its reconnects and the phone tunnels live in
// Go. The status is mirrored here for the synchronous readers (pushCapable,
// getMobileRelayLiveStatus): every answer from Go and every `status` op Go
// sends refreshes it.

export type MobileRelayLinkState = 'stopped' | 'connecting' | 'connected' | 'error' | 'replaced';

export interface MobileRelayLinkStatus {
    state: MobileRelayLinkState;
    lastError: string | null;
    connectedAt: number | null;
    activeTunnels: number;
    lastPhoneActivityAt: number | null;
}

export interface GoMobileRelayConfig {
    serverUrl: string;
    connectCode: string;
    registrationKey?: string;
    e2eEncryption: boolean;
    deviceName: string;
    retiredCodes: string[];
    logFile: string | null;
}

export type GoBridgePost = (body: unknown) => Promise<any>;

const STATES = new Set(['stopped', 'connecting', 'connected', 'error', 'replaced']);

export const STOPPED_STATUS: MobileRelayLinkStatus = {
    state: 'stopped',
    lastError: null,
    connectedAt: null,
    activeTunnels: 0,
    lastPhoneActivityAt: null,
};

/** A status object from Go, or null when it is not one. */
export function parseLinkStatus(raw: unknown): MobileRelayLinkStatus | null {
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
    const s = raw as Record<string, unknown>;
    if (typeof s.state !== 'string' || !STATES.has(s.state)) return null;
    const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : null);
    return {
        state: s.state as MobileRelayLinkState,
        lastError: typeof s.lastError === 'string' ? s.lastError : null,
        connectedAt: num(s.connectedAt),
        activeTunnels: num(s.activeTunnels) ?? 0,
        lastPhoneActivityAt: num(s.lastPhoneActivityAt),
    };
}

export class GoMobileRelayLink {
    private status: MobileRelayLinkStatus = { ...STOPPED_STATUS };
    private pending: Promise<void> = Promise.resolve();

    constructor(private readonly post: GoBridgePost) {}

    getStatus(): MobileRelayLinkStatus {
        return { ...this.status };
    }

    setStatus(raw: unknown): void {
        const status = parseLinkStatus(raw);
        if (status) this.status = status;
    }

    /** The apply in flight (the bridge awaits it before answering a sync). */
    settled(): Promise<void> {
        return this.pending;
    }

    /** Run config in Go (null stops the relay). Rejects when Go did not take it. */
    apply(config: GoMobileRelayConfig | null): Promise<void> {
        const run = this.pending
            .catch(() => {})
            .then(async () => {
                const out = await this.post({ op: 'apply', config });
                this.setStatus(out?.status);
            });
        this.pending = run;
        return run;
    }

    /**
     * G37: Go reads the relay settings and applies them (LAN direct too);
     * queued behind any apply like one. Rejects when Go did not take it.
     */
    sync(): Promise<void> {
        const run = this.pending
            .catch(() => {})
            .then(async () => {
                const out = await this.post({ op: 'sync' });
                this.setStatus(out?.status);
            });
        this.pending = run;
        return run;
    }

    /** MobileRelayClient.push: sent only while connected; Go sends it on. */
    push(frame: Record<string, unknown>): boolean {
        if (this.status.state !== 'connected') return false;
        this.post({ op: 'push', frame })
            .then(out => this.setStatus(out?.status))
            .catch(() => {});
        return true;
    }

    async reconnect(): Promise<boolean> {
        const out = await this.post({ op: 'reconnect' });
        this.setStatus(out?.status);
        return out?.ok === true;
    }
}
