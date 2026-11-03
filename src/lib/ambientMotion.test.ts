import { describe, expect, it } from 'vitest';
import { SHIMMER_ANIMATION_NAME, alignShimmerAnimations } from './ambientMotion';

describe('alignShimmerAnimations', () => {
    it('pins only the shimmer sweep to the timeline origin', () => {
        const shimmer = { animationName: SHIMMER_ANIMATION_NAME, startTime: 1234.5 as number | null };
        const other = { animationName: 'fade-in', startTime: 99 as number | null };
        expect(alignShimmerAnimations([other, shimmer])).toBe(true);
        expect(shimmer.startTime).toBe(0);
        expect(other.startTime).toBe(99);
    });

    it('reports when the element has no shimmer sweep', () => {
        expect(alignShimmerAnimations([{ animationName: 'fade-in', startTime: 5 }])).toBe(false);
    });
});
