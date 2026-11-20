import { describe, expect, it } from 'vitest';
import { stepCompactionAnchor } from './stepCompactionAnchor';

describe('stepCompactionAnchor', () => {
    const a = { id: 'a' };
    const b = { id: 'b' };
    const prev = { id: 'prev' };

    it("anchors step N on the call's previous step", () => {
        expect(stepCompactionAnchor(2, 0, [a, b], undefined)).toBe(b);
        expect(stepCompactionAnchor(1, 3, [a], prev)).toBe(a);
    });

    it("leaves the first call's step 0 to the turn-start decision", () => {
        expect(stepCompactionAnchor(0, 0, [], undefined)).toBe('skip');
        expect(stepCompactionAnchor(0, 0, [], prev)).toBe('skip');
    });

    it("checks a continuation call's step 0 against the previous call's last step", () => {
        // Auto-continue / steering / the AttemptCompletion retry re-send the
        // previous call's last tool results as step 0: a 353k request on a
        // 272k window went out unchecked this way.
        expect(stepCompactionAnchor(0, 1, [], prev)).toBe(prev);
        expect(stepCompactionAnchor(0, 4, [], prev)).toBe(prev);
    });

    it('skips a continuation step 0 with nothing to anchor on', () => {
        expect(stepCompactionAnchor(0, 1, [], undefined)).toBe('skip');
    });
});
