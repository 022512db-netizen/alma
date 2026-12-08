import { describe, expect, it } from 'vitest';
import { ResponseWindow } from './relay-response-window';

const CHUNK = 32 * 1024;

/**
 * A sender that keeps the window full over a link with `rtt` ms of path delay
 * and `rate` bytes/ms of bottleneck bandwidth; returns the window after `ms`.
 */
function run(rtt: number, rate: number, ms: number): ResponseWindow {
    let t = 0;
    const w = new ResponseWindow(() => t);
    // Bytes leave the bottleneck one after another: each chunk is delivered
    // once the link has drained everything before it, then the ack takes rtt/2.
    let linkFreeAt = 0;
    const acks: { at: number; n: number }[] = [];
    while (t < ms) {
        while (w.hasRoom()) {
            w.onSent(CHUNK);
            const start = Math.max(t + rtt / 2, linkFreeAt);
            linkFreeAt = start + CHUNK / rate;
            acks.push({ at: linkFreeAt + rtt / 2, n: CHUNK });
        }
        acks.sort((a, b) => a.at - b.at);
        const next = acks.shift()!;
        t = next.at;
        w.onAck(next.n);
    }
    return w;
}

describe('ResponseWindow', () => {
    it('starts at the fixed 256 KB window', () => {
        const w = new ResponseWindow(() => 0);
        expect(w.bytes).toBe(256 * 1024);
        w.onSent(256 * 1024);
        expect(w.hasRoom()).toBe(false);
        w.onAck(CHUNK);
        expect(w.hasRoom()).toBe(true);
    });

    it('grows on a far, fast link (400 ms, 40 MB/s) so the window reaches the 16 MiB cap', () => {
        const w = run(400, 40_000, 10_000);
        // BDP = 16 MB; it reaches the cap instead of staying at 256 KB (640 KB/s).
        expect(w.bytes).toBe(ResponseWindow.MAX);
        // 400 ms, 10 MB/s (BDP = 4 MB) still climbs past 4 MiB cleanly.
        const w10 = run(400, 10_000, 10_000);
        expect(w10.bytes).toBeGreaterThanOrEqual(4 * 1024 * 1024);
    });

    it('stays at the floor on a slow link where bytes queue in front of the phone (60 ms, 100 KB/s)', () => {
        const w = run(60, 100, 20_000);
        expect(w.bytes).toBe(ResponseWindow.MIN);
    });

    it('settles near what a medium link holds without letting the queue run away (200 ms, 2 MB/s)', () => {
        const w = run(200, 2_000, 20_000);
        // BDP is 400 KB: it may grow past the floor but not to the cap.
        expect(w.bytes).toBeGreaterThan(ResponseWindow.MIN);
        expect(w.bytes).toBeLessThan(ResponseWindow.MAX);
    });

    it('does not grow while the sender has less to send than the window', () => {
        let t = 0;
        const w = new ResponseWindow(() => t);
        for (let i = 0; i < 50; i++) {
            w.onSent(CHUNK);
            t += 400;
            w.onAck(CHUNK);
        }
        expect(w.bytes).toBe(ResponseWindow.MIN);
    });

    it('ignores an acknowledgement for more than was sent', () => {
        const w = new ResponseWindow(() => 0);
        w.onSent(CHUNK);
        w.onAck(10 * CHUNK);
        expect(w.unacked).toBe(0);
        w.onSent(CHUNK);
        expect(w.unacked).toBe(CHUNK);
    });
});
