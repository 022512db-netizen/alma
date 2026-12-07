import { afterEach, describe, expect, it } from 'vitest';
import { eventLoopBlockedMsSince, recordEventLoopLag, resetEventLoopLagForTests } from './eventLoopLag';

afterEach(() => resetEventLoopLagForTests());

describe('event loop lag', () => {
    it('sums the blocked time after a moment, counting only the part of a block after it', () => {
        const t0 = 1_000_000;
        recordEventLoopLag(5_000, t0 - 10_000); // before the window
        recordEventLoopLag(20, t0 + 1_000); // noise, ignored
        recordEventLoopLag(4_000, t0 + 2_000); // 4 s long, ending 2 s in: 2 s of it inside
        recordEventLoopLag(30_000, t0 + 31_000); // a 30 s block inside the window
        expect(eventLoopBlockedMsSince(t0)).toBe(30_000 + 2_000);
    });

    it('sees nothing when the loop was free', () => {
        expect(eventLoopBlockedMsSince(Date.now() - 60_000)).toBe(0);
    });
});
