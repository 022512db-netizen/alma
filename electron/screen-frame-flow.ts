/**
 * How the JPEG picture flows on `/ws/screen` (screen-live.ts), and how
 * often it froze.
 *
 * The old rule sent every helper screenshot while the socket's own queue
 * held under 1.5 MB. Over the relay the queue that grows is not that one:
 * the relay reads the socket at once and buffers further down (the
 * stream's credit window, the relay itself), so at ~150 KB a frame and
 * ~150–250 KB/s of relay a picture reached the phone seconds after it was
 * taken, behind a backlog of older ones nobody would see (postmortem 351).
 *
 * A viewer that connects with `ack=1` (as /ws/chrome's) acks each frame it
 * has drawn ({type:'frame_ack', frame: seq}; not `seq`, which an older
 * computer would take for the numbering of the phone's input):
 *   - at most FLOW_MAX_IN_FLIGHT frames, FLOW_MAX_IN_FLIGHT_BYTES between
 *     them, are on their way: the pump skips a capture rather than queue it,
 *     so the next frame sent is always the newest;
 *   - a frame not acked within FLOW_ACK_TIMEOUT_MS counts as lost, so a
 *     dropped ack cannot stall the picture;
 *   - a slow link takes smaller pictures (FLOW_TIERS), a fast one larger
 *     again.
 * A phone that never acks (an older app) keeps the socket's own queue
 * under FLOW_NO_ACK_BUFFER, far below the old 1.5 MB.
 *
 * Freeze: the time between two pictures the phone got, while the JPEG
 * carries the picture: FREEZE_BUCKETS_MS sorts them.
 */

export const FLOW_MAX_IN_FLIGHT = 2;
export const FLOW_MAX_IN_FLIGHT_BYTES = 600_000;
export const FLOW_NO_ACK_BUFFER = 256_000;
export const FLOW_ACK_TIMEOUT_MS = 3_000;

export interface FlowTier {
    maxWidth: number;
    quality: number;
}

/** Picture sizes, sharpest first. */
export const FLOW_TIERS: readonly FlowTier[] = [
    { maxWidth: 1280, quality: 0.55 },
    { maxWidth: 1024, quality: 0.5 },
    { maxWidth: 800, quality: 0.45 },
    { maxWidth: 640, quality: 0.4 },
    { maxWidth: 480, quality: 0.4 },
];

/** A frame taking longer than this to be drawn steps the picture down. */
const SLOW_DELIVERY_MS = 900;
/** One taking less than this, for a while, steps it up again. */
const FAST_DELIVERY_MS = 300;
const STEP_DOWN_GAP_MS = 2_000;
/**
 * The link's own round trip (a relay's, say) is no sign of a picture too big
 * for it: the quickest recent delivery, up to RTT_ALLOWANCE_MS, is added to
 * both marks. Without it a relay's delay alone stepped the picture down and
 * never let it back up (Discord: Axel Burks).
 */
const RTT_ALLOWANCE_MS = 400;
const RTT_SAMPLES = 16;
const STEP_UP_GAP_MS = 6_000;

export const FREEZE_BUCKETS_MS = [250, 500, 1_000, 2_000, 5_000, 10_000] as const;
/** A gap this long or longer is a freeze worth a log line. */
export const FREEZE_LOG_MS = 2_000;

export interface FlowSnapshot {
    acking: boolean;
    inFlight: number;
    inFlightBytes: number;
    sent: number;
    acked: number;
    lost: number;
    skipped: number;
    tier: number;
    maxWidth: number;
    quality: number;
    /** Smoothed time from send to the phone's ack. */
    deliveryMs: number;
    lastDeliveryMs: number;
    /** Since the phone last got a picture (-1: none yet). */
    sinceDeliveredMs: number;
    /** Gaps between delivered pictures, counted by FREEZE_BUCKETS_MS (the last: longer than all). */
    gaps: Record<string, number>;
    worstGapMs: number;
}

export class FrameFlow {
    private readonly inFlight = new Map<number, { at: number; bytes: number }>();
    private acking = false;
    private tierIndex = 0;
    private deliveryEwma = 0;
    private lastDelivery = 0;
    private tierChangedAt = 0;
    private fastSince = 0;
    private deliveredAt = 0;
    private sent = 0;
    private acked = 0;
    private lost = 0;
    private skipped = 0;
    private readonly gaps = new Array<number>(FREEZE_BUCKETS_MS.length + 1).fill(0);
    private worstGap = 0;
    private recent: number[] = [];

    /** acks: the viewer said it acks (`/ws/screen?ack=1`). */
    constructor(
        private readonly now: () => number = Date.now,
        acks = false
    ) {
        this.acking = acks;
    }

    /** The phone acks: flow by its acks from now on. */
    get acks(): boolean {
        return this.acking;
    }

    tier(): FlowTier {
        return FLOW_TIERS[this.tierIndex];
    }

    /** May a new frame go out, with the socket's own queue at `buffered` bytes? */
    canSend(buffered: number): boolean {
        if (buffered > FLOW_NO_ACK_BUFFER) return false;
        if (!this.acking) return true;
        this.expire();
        // A slow link carries one picture at a time: a second one queued
        // behind it would only arrive older.
        const most = this.deliveryEwma >= this.slowMark() / 2 ? 1 : FLOW_MAX_IN_FLIGHT;
        if (this.inFlight.size >= most) return false;
        let bytes = 0;
        for (const f of this.inFlight.values()) bytes += f.bytes;
        return bytes < FLOW_MAX_IN_FLIGHT_BYTES;
    }

    /** A frame went out. */
    noteSent(seq: number, bytes: number): void {
        this.sent += 1;
        if (this.acking) this.inFlight.set(seq, { at: this.now(), bytes });
    }

    /** A capture was taken but not sent (the link was full). */
    noteSkipped(): void {
        this.skipped += 1;
    }

    /**
     * The phone drew frame `seq`. Returns the gap since the picture before
     * it, when that gap is a freeze worth logging.
     */
    ack(seq: number): { gapMs: number } | undefined {
        // Any ack (the phone sends seq 0 as it connects) says it acks.
        this.acking = true;
        const f = this.inFlight.get(seq);
        if (!f) return undefined;
        const now = this.now();
        // Older frames still in flight were overtaken (a lost ack, or the
        // phone drew only the newest): they are not waited on any longer.
        for (const s of [...this.inFlight.keys()]) if (s <= seq) this.inFlight.delete(s);
        this.acked += 1;
        const delivery = now - f.at;
        this.lastDelivery = delivery;
        this.deliveryEwma = this.deliveryEwma === 0 ? delivery : this.deliveryEwma * 0.7 + delivery * 0.3;
        this.adapt(now);
        this.recent.push(delivery);
        if (this.recent.length > RTT_SAMPLES) this.recent.shift();
        let freeze: { gapMs: number } | undefined;
        if (this.deliveredAt > 0) {
            const gap = now - this.deliveredAt;
            this.countGap(gap);
            if (gap >= FREEZE_LOG_MS) freeze = { gapMs: gap };
        }
        this.deliveredAt = now;
        return freeze;
    }

    /**
     * The JPEG stopped carrying the picture (the video took over): the
     * time until it carries it again is not a freeze of this flow.
     */
    pause(): void {
        this.inFlight.clear();
        this.deliveredAt = 0;
    }

    snapshot(): FlowSnapshot {
        const now = this.now();
        let bytes = 0;
        for (const f of this.inFlight.values()) bytes += f.bytes;
        const gaps: Record<string, number> = {};
        FREEZE_BUCKETS_MS.forEach((b, i) => (gaps[`<${b}ms`] = this.gaps[i]));
        gaps[`>=${FREEZE_BUCKETS_MS[FREEZE_BUCKETS_MS.length - 1]}ms`] = this.gaps[FREEZE_BUCKETS_MS.length];
        const t = this.tier();
        return {
            acking: this.acking,
            inFlight: this.inFlight.size,
            inFlightBytes: bytes,
            sent: this.sent,
            acked: this.acked,
            lost: this.lost,
            skipped: this.skipped,
            tier: this.tierIndex,
            maxWidth: t.maxWidth,
            quality: t.quality,
            deliveryMs: Math.round(this.deliveryEwma),
            lastDeliveryMs: this.lastDelivery,
            sinceDeliveredMs: this.deliveredAt > 0 ? now - this.deliveredAt : -1,
            gaps,
            worstGapMs: this.worstGap,
        };
    }

    private expire(): void {
        const now = this.now();
        // A picture still on its way after SLOW_DELIVERY_MS: the next one is
        // taken smaller, without waiting to hear how slow this one was.
        const oldest = Math.min(...[...this.inFlight.values()].map(f => f.at));
        if (now - oldest > this.slowMark()) this.stepDown(now);
        for (const [s, f] of this.inFlight) {
            if (now - f.at < FLOW_ACK_TIMEOUT_MS) continue;
            this.inFlight.delete(s);
            this.lost += 1;
            // Not drawn in time: the link is slower than this picture size.
            this.stepDown(now);
        }
    }

    /** The quickest of the recent deliveries, up to RTT_ALLOWANCE_MS. */
    private rtt(): number {
        return this.recent.length === 0 ? 0 : Math.min(RTT_ALLOWANCE_MS, ...this.recent);
    }

    private slowMark(): number {
        return SLOW_DELIVERY_MS + this.rtt();
    }

    private adapt(now: number): void {
        if (this.deliveryEwma > this.slowMark()) {
            this.fastSince = 0;
            this.stepDown(now);
            return;
        }
        if (this.deliveryEwma >= FAST_DELIVERY_MS + this.rtt()) {
            this.fastSince = 0;
            return;
        }
        if (this.fastSince === 0) this.fastSince = now;
        if (this.tierIndex > 0 && now - this.fastSince >= STEP_UP_GAP_MS && now - this.tierChangedAt >= STEP_UP_GAP_MS) {
            this.tierIndex -= 1;
            this.tierChangedAt = now;
            this.fastSince = now;
        }
    }

    private stepDown(now: number): void {
        if (this.tierIndex >= FLOW_TIERS.length - 1 || now - this.tierChangedAt < STEP_DOWN_GAP_MS) return;
        this.tierIndex += 1;
        this.tierChangedAt = now;
    }

    private countGap(gap: number): void {
        let i = FREEZE_BUCKETS_MS.findIndex(b => gap < b);
        if (i < 0) i = FREEZE_BUCKETS_MS.length;
        this.gaps[i] += 1;
        if (gap > this.worstGap) this.worstGap = gap;
    }
}

/**
 * The main thread's stalls: a timer that should fire every
 * LOOP_TICK_MS and is late by more than LOOP_STALL_MS was held up by
 * something synchronous. Every input, ack and frame of every phone waits
 * behind such a stall.
 */
export const LOOP_TICK_MS = 250;
export const LOOP_STALL_MS = 200;

export interface LoopStall {
    at: number;
    ms: number;
}

export class LoopLagMonitor {
    private timer: NodeJS.Timeout | null = null;
    private expected = 0;
    private readonly ring: LoopStall[] = [];
    private worst = 0;
    private count = 0;
    private users = 0;

    constructor(
        private readonly onStall: (s: LoopStall) => void = () => undefined,
        private readonly now: () => number = Date.now
    ) {}

    /** Watch while someone needs it; stop when the last one leaves. */
    retain(): void {
        this.users += 1;
        if (this.timer) return;
        this.expected = this.now() + LOOP_TICK_MS;
        this.timer = setInterval(() => this.tick(), LOOP_TICK_MS);
        this.timer.unref?.();
    }

    release(): void {
        this.users = Math.max(0, this.users - 1);
        if (this.users > 0 || !this.timer) return;
        clearInterval(this.timer);
        this.timer = null;
    }

    tick(): void {
        const now = this.now();
        const late = now - this.expected;
        this.expected = now + LOOP_TICK_MS;
        if (late < LOOP_STALL_MS) return;
        const s = { at: now, ms: late };
        this.count += 1;
        if (late > this.worst) this.worst = late;
        this.ring.push(s);
        if (this.ring.length > 50) this.ring.shift();
        this.onStall(s);
    }

    snapshot(): { stalls: number; worstMs: number; recent: LoopStall[] } {
        return { stalls: this.count, worstMs: this.worst, recent: this.ring.slice(-10) };
    }
}
