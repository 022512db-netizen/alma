import { describe, expect, it } from 'vitest';
import {
    FLOW_ACK_TIMEOUT_MS,
    FLOW_MAX_IN_FLIGHT,
    FLOW_NO_ACK_BUFFER,
    FLOW_TIERS,
    FrameFlow,
    LoopLagMonitor,
    LOOP_TICK_MS,
} from './screen-frame-flow';

const clock = () => {
    let t = 1_000_000;
    return { now: () => t, advance: (ms: number) => (t += ms) };
};

describe('FrameFlow', () => {
    it('without acks, keeps only the socket queue short', () => {
        const c = clock();
        const f = new FrameFlow(c.now);
        expect(f.canSend(0)).toBe(true);
        for (let s = 1; s <= 10; s++) f.noteSent(s, 140_000);
        expect(f.canSend(FLOW_NO_ACK_BUFFER)).toBe(true);
        expect(f.canSend(FLOW_NO_ACK_BUFFER + 1)).toBe(false);
        expect(f.snapshot().inFlight).toBe(0);
    });

    it('with acks, holds at most two frames in flight, then sends the newest', () => {
        const c = clock();
        const f = new FrameFlow(c.now);
        f.ack(0); // the phone says it acks
        f.noteSent(1, 100_000);
        f.noteSent(2, 100_000);
        expect(f.canSend(0)).toBe(false);
        c.advance(200);
        expect(f.ack(1)).toBeUndefined();
        expect(f.canSend(0)).toBe(true);
        expect(FLOW_MAX_IN_FLIGHT).toBe(2);
    });

    it('caps the bytes in flight', () => {
        const f = new FrameFlow(clock().now);
        f.ack(0);
        f.noteSent(1, 650_000);
        expect(f.canSend(0)).toBe(false);
    });

    it('an ack for a newer frame releases the older ones', () => {
        const c = clock();
        const f = new FrameFlow(c.now);
        f.ack(0);
        f.noteSent(1, 10);
        f.noteSent(2, 10);
        c.advance(100);
        f.ack(2);
        expect(f.snapshot().inFlight).toBe(0);
    });

    it('a lost ack cannot stall the picture', () => {
        const c = clock();
        const f = new FrameFlow(c.now);
        f.ack(0);
        f.noteSent(1, 10);
        f.noteSent(2, 10);
        c.advance(FLOW_ACK_TIMEOUT_MS - 1);
        expect(f.canSend(0)).toBe(false);
        c.advance(1);
        expect(f.canSend(0)).toBe(true);
        expect(f.snapshot().lost).toBe(2);
    });

    it('steps the picture down on a slow link and up again on a fast one', () => {
        const c = clock();
        const f = new FrameFlow(c.now);
        f.ack(0);
        let seq = 0;
        const deliver = (ms: number) => {
            f.noteSent(++seq, 10);
            c.advance(ms);
            f.ack(seq);
        };
        deliver(1500);
        expect(f.tier()).toBe(FLOW_TIERS[1]);
        // Not again at once: the new size gets its own measurements.
        deliver(1500);
        expect(f.tier()).toBe(FLOW_TIERS[1]);
        deliver(1500);
        expect(f.tier()).toBe(FLOW_TIERS[2]);
        for (let i = 0; i < 200; i++) deliver(100);
        expect(f.tier()).toBe(FLOW_TIERS[0]);
    });

    it("a relay's round trip alone neither steps the picture down nor keeps it small (Discord: Axel Burks)", () => {
        const c = clock();
        const f = new FrameFlow(c.now);
        f.ack(0);
        let seq = 0;
        const deliver = (ms: number) => {
            f.noteSent(++seq, 10);
            c.advance(ms);
            f.ack(seq);
        };
        for (let i = 0; i < 3; i++) deliver(1500);
        expect(f.tier()).toBe(FLOW_TIERS[2]);
        for (let i = 0; i < 200; i++) deliver(650);
        expect(f.tier()).toBe(FLOW_TIERS[0]);
        for (let i = 0; i < 50; i++) deliver(1200);
        expect(f.tier()).toBe(FLOW_TIERS[0]);
    });

    it('sorts the gaps between pictures and says which are freezes', () => {
        const c = clock();
        const f = new FrameFlow(c.now);
        f.ack(0);
        f.noteSent(1, 10);
        c.advance(100);
        expect(f.ack(1)).toBeUndefined(); // the first: no gap yet
        f.noteSent(2, 10);
        c.advance(120);
        expect(f.ack(2)).toBeUndefined();
        f.noteSent(3, 10);
        c.advance(2600);
        expect(f.ack(3)).toEqual({ gapMs: 2600 });
        f.pause();
        f.noteSent(4, 10);
        c.advance(30_000);
        // Video carried the picture meanwhile: not a freeze.
        expect(f.ack(4)).toBeUndefined();
        const s = f.snapshot();
        expect(s.gaps['<250ms']).toBe(1);
        expect(s.gaps['<5000ms']).toBe(1);
        expect(s.worstGapMs).toBe(2600);
    });
});

describe('LoopLagMonitor', () => {
    it('records a timer held up by synchronous work', () => {
        const c = clock();
        const seen: number[] = [];
        const m = new LoopLagMonitor(s => seen.push(s.ms), c.now);
        m.retain();
        c.advance(LOOP_TICK_MS);
        m.tick();
        c.advance(LOOP_TICK_MS + 1200);
        m.tick();
        m.release();
        expect(seen).toEqual([1200]);
        expect(m.snapshot().worstMs).toBe(1200);
    });
});

/**
 * The relay link, simulated: the phone's JPEG picture through a link of
 * `bw` bytes/s (what the screen's stream gets of the relay, shared with
 * every other response) and `latency` ms one way. The relay reads the
 * socket as long as its own buffer (credit window, E2E queue, relay)
 * holds under `downstream` bytes, so the socket's bufferedAmount only
 * grows past that. The helper captures every 125 ms.
 */
interface LinkRun {
    fps: number;
    staleP50: number;
    staleP95: number;
    staleMax: number;
    /** Share of the time the phone showed a picture older than 1 s. */
    staleOver1s: number;
    gaps: Record<string, number>;
    worstGap: number;
}

function simulate(policy: 'old' | 'new', seconds = 120): LinkRun {
    const step = 5;
    const latency = 150;
    const downstream = 1_000_000;
    // ~100 KB/s with dips to 30 KB/s for 4 s in every 15 (the threads
    // refetch storm sharing the relay).
    const bw = (t: number) => (t % 15_000 >= 11_000 ? 30_000 : 100_000);
    const size = (maxWidth: number) => Math.round(140_000 * (maxWidth / 1280) ** 2);
    const c = clock();
    const t0 = c.now();
    const flow = new FrameFlow(c.now);
    if (policy === 'new') flow.ack(0);
    type F = { seq: number; captured: number; bytes: number; left: number };
    const queue: F[] = [];
    const arrivals: { at: number; f: F }[] = [];
    const acks: { at: number; seq: number }[] = [];
    let seq = 0;
    let shown: F | null = null;
    let shownAt = 0;
    let nextShot = 0;
    let delivered = 0;
    const stale: number[] = [];
    const gapsMs: number[] = [];
    for (let t = 0; t < seconds * 1000; t += step) {
        c.advance(step);
        const now = c.now();
        // Acks back at the Mac.
        while (acks.length && acks[0].at <= now) flow.ack(acks.shift()!.seq);
        // The pump.
        if (t >= nextShot) {
            nextShot = t + 125;
            const queued = queue.reduce((a, f) => a + f.left, 0);
            const buffered = Math.max(0, queued - downstream);
            const ok = policy === 'old' ? buffered <= 1_500_000 : flow.canSend(buffered);
            if (ok) {
                const bytes = size(policy === 'old' ? 1280 : flow.tier().maxWidth);
                seq += 1;
                queue.push({ seq, captured: now, bytes, left: bytes });
                flow.noteSent(seq, bytes);
            } else flow.noteSkipped();
        }
        // The link.
        let budget = (bw(t) * step) / 1000;
        while (budget > 0 && queue.length) {
            const head = queue[0];
            const n = Math.min(budget, head.left);
            head.left -= n;
            budget -= n;
            if (head.left <= 0) {
                queue.shift();
                arrivals.push({ at: now + latency, f: head });
            }
        }
        // The phone draws the newest arrival and acks it.
        while (arrivals.length && arrivals[0].at <= now) {
            const a = arrivals.shift()!;
            if (shown && a.f.seq < shown.seq) continue;
            if (shown) gapsMs.push(now - shownAt);
            shown = a.f;
            shownAt = now;
            delivered += 1;
            if (policy === 'new') acks.push({ at: now + latency + 20, seq: a.f.seq });
        }
        if (t % 100 === 0 && t > 5_000 && shown) stale.push(now - shown.captured);
    }
    stale.sort((a, b) => a - b);
    const q = (p: number) => stale[Math.min(stale.length - 1, Math.floor(p * stale.length))];
    const buckets = [250, 500, 1000, 2000, 5000, 10_000];
    const gaps: Record<string, number> = {};
    for (const b of buckets) gaps[`<${b}ms`] = 0;
    gaps['>=10000ms'] = 0;
    for (const g of gapsMs) {
        const b = buckets.find(x => g < x);
        gaps[b ? `<${b}ms` : '>=10000ms'] += 1;
    }
    void t0;
    return {
        fps: +(delivered / seconds).toFixed(2),
        staleP50: q(0.5),
        staleP95: q(0.95),
        staleMax: stale[stale.length - 1],
        staleOver1s: +(stale.filter(s => s > 1000).length / stale.length).toFixed(3),
        gaps,
        worstGap: Math.max(...gapsMs),
    };
}

describe('the JPEG picture over a slow relay (simulated)', () => {
    it('stays within a second or so of the screen, where the old rule fell many seconds behind', () => {
        const before = simulate('old');
        const after = simulate('new');
        console.log('[screen-frame-flow] before', JSON.stringify(before));
        console.log('[screen-frame-flow] after ', JSON.stringify(after));
        // The old rule: the phone's picture was many seconds old.
        expect(before.staleP50).toBeGreaterThan(10_000);
        expect(after.staleP50).toBeLessThan(1_000);
        expect(after.staleP95).toBeLessThan(2_500);
        expect(after.staleMax).toBeLessThan(4_000);
        expect(after.fps).toBeGreaterThan(before.fps);
        expect(after.worstGap).toBeLessThan(3_000);
    });
});
