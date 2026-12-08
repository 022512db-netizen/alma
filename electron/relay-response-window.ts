/**
 * How much response body may be on its way to a phone that acknowledges what
 * it takes in (`hrack`), over every request together.
 *
 * A fixed 256 KB window keeps a slow cellular downlink from piling bytes up at
 * the relay, but it also caps a link at 256 KB per round trip: through a far
 * relay (a Cloudflare tunnel, a VPS abroad) at 400 ms that is 640 KB/s, however
 * fast both ends are. So the window starts at 256 KB and moves with what the
 * acknowledgements show:
 *
 * - each acknowledged chunk gives a round-trip sample, sent → acknowledged;
 * - while the window was what held the sender back and the samples stay near
 *   the lowest one seen (nothing is queueing), it grows by half once a round
 *   trip, up to {@link MAX};
 * - once samples run well above the lowest (bytes are queueing somewhere in
 *   front of the phone) it shrinks back toward {@link MIN}, never below it, so
 *   a slow link is never worse off than with the fixed window.
 */
export class ResponseWindow {
    static readonly MIN = 256 * 1024;
    /** Matches relay.alma.now FLOW_STREAM_WINDOW_KB=16384 (4x higher high-RTT BDP ceiling). */
    static readonly MAX = 16 * 1024 * 1024;
    /** The lowest sample is forgotten after this long, so a route change is noticed. */
    static readonly MIN_RTT_TTL_MS = 30_000;

    /** The bytes that may be unacknowledged now. */
    bytes = ResponseWindow.MIN;
    private sent = 0;
    private acked = 0;
    /** Parallel FIFO arrays (end byte, timestamp) with O(1) head pointer — zero per-chunk object alloc or splice shift. */
    private logEnd: number[] = [];
    private logAt: number[] = [];
    private logHead = 0;
    private minRtt = Infinity;
    private minRttAt = 0;
    /** The window is adjusted once a round trip: when the bytes sent at the last adjustment are acknowledged. */
    private roundEnd = 0;
    /** Whether the sender waited on the window during this round. */
    private limited = false;

    constructor(private now: () => number = () => performance.now()) {}

    get unacked(): number {
        return this.sent - this.acked;
    }

    /** Whether another chunk may go. */
    hasRoom(): boolean {
        if (this.unacked < this.bytes) return true;
        this.limited = true;
        return false;
    }

    onSent(n: number): void {
        this.sent += n;
        this.logEnd.push(this.sent);
        this.logAt.push(this.now());
    }

    /** The phone took in `n` more bytes. */
    onAck(n: number): void {
        this.acked = Math.min(this.sent, this.acked + n);
        let at: number | undefined;
        let i = this.logHead;
        const len = this.logEnd.length;
        while (i < len && this.logEnd[i] <= this.acked) {
            at = this.logAt[i++];
        }
        if (i === this.logHead) return;
        this.logHead = i;
        if (i === len) {
            this.logEnd.length = 0;
            this.logAt.length = 0;
            this.logHead = 0;
        } else if (i >= 64 && i * 2 >= len) {
            this.logEnd = this.logEnd.slice(i);
            this.logAt = this.logAt.slice(i);
            this.logHead = 0;
        }
        if (at === undefined) return;
        const t = this.now();
        const rtt = t - at;
        if (rtt <= this.minRtt || t - this.minRttAt > ResponseWindow.MIN_RTT_TTL_MS) {
            this.minRtt = rtt;
            this.minRttAt = t;
        }
        if (this.acked < this.roundEnd) return;
        if (rtt > this.minRtt * 2 + 50) {
            this.bytes = Math.max(ResponseWindow.MIN, Math.floor(this.bytes * 0.7));
        } else if (this.limited && rtt <= this.minRtt * 1.25 + 20) {
            this.bytes = Math.min(ResponseWindow.MAX, Math.floor(this.bytes * 1.5));
        }
        this.limited = false;
        this.roundEnd = this.sent;
    }
}
