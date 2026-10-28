// Mobile push — the desktop side of "the phone buzzes when a reply lands".
//
// The phone registers its APNs device token with this desktop over the
// normal API (POST /api/mobile/push-devices). When a turn finishes, or an
// agent raises a question, and nobody is sitting at this Mac looking at
// that conversation, the desktop asks the relay to deliver a push:
//
//   desktop --{t:'push', notifications}--> relay --HTTP/2--> APNs --> phone
//
// The relay holds the APNs signing key (a per-team secret that must never
// ship inside the desktop app); this file only decides *whether* and *what*
// to send, and forgets tokens APNs reports as dead. Delivery through the
// relay is best effort: a desktop that is not paired through a relay simply
// has no way to reach a phone that is asleep, and says so in its status.

export type MobilePushEnvironment = 'production' | 'development';

export interface MobilePushDevice {
    /** APNs device token, lowercase hex. Primary key. */
    token: string;
    platform: 'ios';
    /** Which APNs host the relay must use for this token. */
    environment: MobilePushEnvironment;
    deviceName: string | null;
    appVersion: string | null;
    createdAt: string;
    updatedAt: string;
}

export interface MobilePushStore {
    listMobilePushDevices(): MobilePushDevice[];
    upsertMobilePushDevice(device: MobilePushDevice): void;
    deleteMobilePushDevice(token: string): void;
}

/** One notification as the relay forwards it to APNs. */
export interface MobilePushNotification {
    token: string;
    environment: MobilePushEnvironment;
    /** Same id for updates of the same thing: APNs keeps only the newest. */
    collapseId?: string;
    /** APNs push type; `alert` when absent. A Live Activity takes `liveactivity`. */
    pushType?: 'alert' | 'liveactivity';
    /** APNs priority; 10 when absent. */
    priority?: 5 | 10;
    payload: Record<string, unknown>;
}

export interface MobilePushFrame {
    t: 'push';
    id: string;
    notifications: MobilePushNotification[];
}

export interface MobilePushResult {
    token: string;
    /** HTTP status APNs answered with (0 when the relay could not reach it). */
    status: number;
    reason?: string;
}

export interface MobilePushResultFrame {
    t: 'pushed';
    id: string;
    /** True when the relay has no APNs key configured; nothing was sent. */
    unsupported?: boolean;
    results?: MobilePushResult[];
}

export interface MobilePushTransport {
    /** Hand the frame to the relay. False when there is no live relay socket. */
    send(frame: MobilePushFrame): boolean;
    /**
     * Names this Mac to a phone paired with several: a short hash of the
     * relay connect code, which the phone hashes the same way. Tapping a
     * notification from a Mac the phone is not showing switches to it.
     */
    pairingKey?(): string | null;
}

export interface MobilePushContent {
    threadId: string;
    title: string;
    body: string;
    kind: 'reply' | 'question' | 'agent';
    /** Extra keys the phone reads when the notification is tapped. */
    data?: Record<string, string>;
    /** A notification category the phone registered: its action buttons. */
    category?: string;
}

/** APNs reasons that mean "this token will never work again". */
const DEAD_TOKEN_REASONS = new Set(['BadDeviceToken', 'Unregistered', 'DeviceTokenNotForTopic']);

const TITLE_MAX = 80;
const BODY_MAX = 180;
/** APNs rejects payloads over 4 KiB; ours are tiny, this is a safety net. */
const PAYLOAD_MAX_BYTES = 3_500;

export function isValidDeviceToken(token: unknown): token is string {
    return typeof token === 'string' && /^[0-9a-f]{64,200}$/.test(token);
}

function clamp(text: string, max: number): string {
    const s = text.replace(/\s+/g, ' ').trim();
    return s.length > max ? s.slice(0, max - 1).trimEnd() + '…' : s;
}

export class MobilePushService {
    private counter = 0;
    private lastUnsupportedAt = 0;

    constructor(
        private readonly store: MobilePushStore,
        private readonly transport: MobilePushTransport,
        private readonly now: () => Date = () => new Date()
    ) {}

    listDevices(): MobilePushDevice[] {
        return this.store.listMobilePushDevices();
    }

    /**
     * The phone calls this on every launch and every token rotation; the
     * row is keyed by token so repeats are idempotent.
     */
    registerDevice(input: { token: unknown; platform?: unknown; environment?: unknown; deviceName?: unknown; appVersion?: unknown }): MobilePushDevice {
        if (!isValidDeviceToken(input.token)) throw new Error('Invalid device token');
        const token = input.token.toLowerCase();
        if (input.platform !== undefined && input.platform !== 'ios') throw new Error('Unsupported platform');
        const environment: MobilePushEnvironment = input.environment === 'development' ? 'development' : 'production';
        const existing = this.store.listMobilePushDevices().find(d => d.token === token);
        const nowIso = this.now().toISOString();
        const device: MobilePushDevice = {
            token,
            platform: 'ios',
            environment,
            deviceName: typeof input.deviceName === 'string' ? clamp(input.deviceName, 80) || null : (existing?.deviceName ?? null),
            appVersion: typeof input.appVersion === 'string' ? clamp(input.appVersion, 40) || null : (existing?.appVersion ?? null),
            createdAt: existing?.createdAt ?? nowIso,
            updatedAt: nowIso,
        };
        this.store.upsertMobilePushDevice(device);
        return device;
    }

    unregisterDevice(token: unknown): boolean {
        if (!isValidDeviceToken(token)) return false;
        const t = token.toLowerCase();
        const had = this.store.listMobilePushDevices().some(d => d.token === t);
        if (had) this.store.deleteMobilePushDevice(t);
        return had;
    }

    /** True when at least one phone could receive a push right now. */
    get hasDevices(): boolean {
        return this.store.listMobilePushDevices().length > 0;
    }

    /**
     * Build and send one notification per registered phone. Returns the
     * frame that went out, or null when nothing was sent (no phones, or no
     * relay socket to carry it).
     */
    notify(content: MobilePushContent): MobilePushFrame | null {
        const devices = this.store.listMobilePushDevices();
        if (devices.length === 0) return null;
        const title = clamp(content.title, TITLE_MAX) || 'Alma';
        const body = clamp(content.body, BODY_MAX);
        if (!body) return null;
        const collapseId = `${content.kind}:${content.threadId}`.slice(0, 64);
        const mac = this.transport.pairingKey?.() ?? null;
        const payload: Record<string, unknown> = {
            aps: {
                alert: { title, body },
                sound: 'default',
                'thread-id': content.threadId,
                ...(content.category ? { category: content.category } : {}),
            },
            alma: { kind: content.kind, threadId: content.threadId, ...(mac ? { mac } : {}), ...(content.data ?? {}) },
        };
        if (Buffer.byteLength(JSON.stringify(payload), 'utf8') > PAYLOAD_MAX_BYTES) {
            (payload.aps as { alert: { body: string } }).alert.body = clamp(body, 100);
        }
        const frame: MobilePushFrame = {
            t: 'push',
            id: `p${++this.counter}-${Date.now().toString(36)}`,
            notifications: devices.map(d => ({ token: d.token, environment: d.environment, collapseId, payload })),
        };
        if (!this.transport.send(frame)) return null;
        return frame;
    }

    /**
     * A Live Activity update, to the activity's own push token (not a
     * device token). False when there is no relay socket to carry it.
     */
    updateActivity(update: { token: string; environment: MobilePushEnvironment; payload: Record<string, unknown>; priority: 5 | 10 }): boolean {
        const frame: MobilePushFrame = {
            t: 'push',
            id: `p${++this.counter}-${Date.now().toString(36)}`,
            notifications: [{ ...update, pushType: 'liveactivity' }],
        };
        return this.transport.send(frame);
    }

    /** The relay's answer: prune tokens APNs will never deliver to again. */
    handleResult(frame: MobilePushResultFrame): void {
        if (frame.unsupported) {
            const now = Date.now();
            if (now - this.lastUnsupportedAt > 60 * 60 * 1000) {
                this.lastUnsupportedAt = now;
                console.warn('[MobilePush] The relay has no APNs key configured; phone notifications are not delivered');
            }
            return;
        }
        for (const r of frame.results ?? []) {
            if (!isValidDeviceToken(r.token)) continue;
            const dead = r.status === 410 || (r.status === 400 && !!r.reason && DEAD_TOKEN_REASONS.has(r.reason));
            if (dead) {
                this.store.deleteMobilePushDevice(r.token.toLowerCase());
                console.info('[MobilePush] Dropped dead device token', { reason: r.reason ?? r.status });
            } else if (r.status !== 200) {
                console.warn('[MobilePush] APNs rejected a notification', { status: r.status, reason: r.reason });
            }
        }
    }
}
