import { describe, it, expect } from 'vitest';
import { BoundedSeenSet } from './inbound-dedupe';

describe('BoundedSeenSet (channel inbound idempotency)', () => {
    it('marks first delivery unseen, flags redelivery (the duplicate-user-message bug)', () => {
        const seen = new BoundedSeenSet();
        expect(seen.checkAndMark('user1:om_abc')).toBe(false); // first delivery → process
        expect(seen.checkAndMark('user1:om_abc')).toBe(true); // redelivery → skip
        expect(seen.checkAndMark('user1:om_abc')).toBe(true); // and again
        expect(seen.checkAndMark('user1:om_def')).toBe(false); // different message → process
    });

    it('scopes ids by composite key — same message_id from different senders is distinct', () => {
        const seen = new BoundedSeenSet();
        expect(seen.checkAndMark('userA:42')).toBe(false);
        expect(seen.checkAndMark('userB:42')).toBe(false);
    });

    it('trims to half when exceeding the limit, keeping the MOST RECENT ids', () => {
        const seen = new BoundedSeenSet(10);
        for (let i = 0; i < 11; i++) expect(seen.checkAndMark(`m${i}`)).toBe(false);
        // Recent ids survive the trim — a redelivery right after trim is still caught.
        expect(seen.checkAndMark('m10')).toBe(true);
        expect(seen.checkAndMark('m6')).toBe(true);
        // Ancient ids may be forgotten (accepted trade-off; redelivery window is seconds).
        expect(seen.checkAndMark('m0')).toBe(false);
    });
});
