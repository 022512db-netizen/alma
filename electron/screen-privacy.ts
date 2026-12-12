/**
 * The privacy screen (X: @JasonLeeForOnly, @5u9ar2): while a phone that
 * wants it shows and drives this computer, the native app covers the
 * computer's own monitors with a black curtain the phone's picture leaves
 * out (desktop-native sl_privacy.go).
 *
 * The phone asks with `{type: 'privacy_screen', on}` and hears the
 * `privacyScreen` field of its status: 'off' | 'on' | 'dismissed' (lifted
 * by someone at the computer holding Esc) | 'unsupported'. Old phones never
 * ask; old apps answer 404, which reads as unsupported.
 *
 * The app keeps the curtain only ttlMs past the last ask, so it is asked
 * again every few seconds while any phone that wants it is connected: a
 * server that dies or hangs takes the curtain down with it.
 */

export type PrivacyState = 'off' | 'on' | 'dismissed' | 'unsupported';

export interface PrivacyReply {
    state: PrivacyState;
    error?: string;
    windows?: number[];
}

/** POST /screen/privacy on the native app. */
export type PrivacyPost = (on: boolean, ttlMs: number) => Promise<PrivacyReply>;

export const PRIVACY_HEARTBEAT_MS = 2_000;
export const PRIVACY_TTL_MS = 8_000;
/** How long the curtain outlasts a socket that dropped without saying it left. */
export const PRIVACY_DROP_HOLD_MS = 5_000;

const STATES: readonly string[] = ['off', 'on', 'dismissed', 'unsupported'];

export function parsePrivacyReply(body: unknown): PrivacyReply {
    const b = body && typeof body === 'object' ? (body as Record<string, unknown>) : {};
    const state = typeof b.state === 'string' && STATES.includes(b.state) ? (b.state as PrivacyState) : 'unsupported';
    return {
        state,
        ...(typeof b.error === 'string' && b.error ? { error: b.error } : {}),
        ...(Array.isArray(b.windows) ? { windows: b.windows.filter((w): w is number => typeof w === 'number') } : {}),
    };
}

export class PrivacyScreen {
    private readonly wanted = new Set<object>();
    private readonly listeners = new Set<() => void>();
    private reply: PrivacyReply = { state: 'off' };
    private timer: ReturnType<typeof setInterval> | null = null;
    private inflight: Promise<void> | null = null;
    // Asks queued behind the one in flight: the newest wins.
    private next: { on: boolean; reraise: boolean } | null = null;

    constructor(
        private readonly post: PrivacyPost,
        private readonly opts: { heartbeatMs?: number; ttlMs?: number } = {}
    ) {}

    /** What one socket's status says. */
    stateFor(owner: object): PrivacyState {
        if (this.wanted.has(owner)) return this.reply.state === 'off' ? 'on' : this.reply.state;
        return this.reply.state === 'unsupported' && this.wanted.size > 0 ? 'unsupported' : 'off';
    }

    /** The curtain's windows (for captures that leave windows out by id). */
    windows(): number[] {
        return this.reply.state === 'on' ? (this.reply.windows ?? []) : [];
    }

    get active(): boolean {
        return this.wanted.size > 0;
    }

    /** Hear every change of state (to send the phones a status). */
    subscribe(listener: () => void): () => void {
        this.listeners.add(listener);
        return () => this.listeners.delete(listener);
    }

    /** A phone turns it on or off. */
    set(owner: object, on: boolean): void {
        if (!on) {
            this.release(owner);
            return;
        }
        const fresh = !this.wanted.has(owner);
        this.wanted.add(owner);
        // Lifted at the computer: asked for again, it comes back up (the
        // app keeps it lifted until it is turned off and on).
        const reraise = this.reply.state === 'dismissed';
        if (fresh || reraise) this.ask(true, reraise);
        this.ensureTimer();
        if (fresh) this.emit();
    }

    /** A phone turned it off or left. */
    release(owner: object): void {
        if (!this.wanted.delete(owner)) return;
        if (this.wanted.size === 0) {
            this.stopTimer();
            this.ask(false, false);
        } else {
            this.emit();
        }
    }

    /**
     * A phone's socket dropped without saying it left. Picking another
     * monitor or window on the phone opens a new socket, and the curtain came
     * down for the seconds until that one asked for it again, the computer's
     * screen in plain view (Discord: Axel Burks); it stays up `holdMs` for
     * that ask instead.
     */
    releaseLater(owner: object, holdMs = PRIVACY_DROP_HOLD_MS): void {
        if (!this.wanted.has(owner)) return;
        setTimeout(() => this.release(owner), holdMs).unref?.();
    }

    /** Every phone gone (shutdown). */
    releaseAll(): void {
        if (this.wanted.size === 0) return;
        this.wanted.clear();
        this.stopTimer();
        this.ask(false, false);
    }

    /** The asks in flight have been answered (tests). */
    async settled(): Promise<void> {
        while (this.inflight) await this.inflight;
    }

    private ensureTimer() {
        if (this.timer) return;
        this.timer = setInterval(() => {
            if (this.wanted.size > 0 && !this.inflight) this.ask(true, false);
        }, this.opts.heartbeatMs ?? PRIVACY_HEARTBEAT_MS);
        this.timer.unref?.();
    }

    private stopTimer() {
        if (this.timer) clearInterval(this.timer);
        this.timer = null;
    }

    private ask(on: boolean, reraise: boolean) {
        if (this.inflight) {
            // An off then an on behind it must still lift the old curtain:
            // keep the re-raise of a queued on.
            this.next = { on, reraise: reraise || (this.next?.reraise ?? false) || (on && this.next?.on === false) };
            return;
        }
        this.inflight = this.run(on, reraise).finally(() => {
            this.inflight = null;
            const n = this.next;
            this.next = null;
            if (n && n.on === (this.wanted.size > 0)) this.ask(n.on, n.reraise);
        });
    }

    private async run(on: boolean, reraise: boolean) {
        const ttl = this.opts.ttlMs ?? PRIVACY_TTL_MS;
        let reply: PrivacyReply;
        try {
            if (reraise) await this.post(false, ttl);
            reply = await this.post(on, ttl);
        } catch (e) {
            reply = on ? { state: 'unsupported', error: e instanceof Error ? e.message : String(e) } : { state: 'off' };
        }
        // An answer to an ask nobody wants any more.
        if (on && this.wanted.size === 0) return;
        const before = this.reply;
        this.reply = reply;
        if (before.state !== reply.state) {
            if (reply.state === 'unsupported') console.warn(`[screen-live] privacy screen unsupported: ${reply.error ?? ''}`);
            else console.log(`[screen-live] privacy screen ${reply.state}`);
            this.emit();
        }
    }

    private emit() {
        for (const l of this.listeners) {
            try {
                l();
            } catch {
                // a closed socket
            }
        }
    }
}
