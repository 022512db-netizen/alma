import { describe, expect, it } from 'vitest';
import { mergeAutoSelection } from './autoSelectionOrder';

describe('mergeAutoSelection', () => {
    it('keeps earlier picks in place and appends new ones', () => {
        expect(mergeAutoSelection(['a', 'b'], ['c', 'a'])).toEqual(['a', 'b', 'c']);
    });

    it('gives the same order whether this turn picked a subset or nothing', () => {
        const earlier = ['web-search', 'image-gen', 'pdf'];
        expect(mergeAutoSelection(earlier, ['pdf'])).toEqual(earlier);
        expect(mergeAutoSelection(earlier, [])).toEqual(earlier);
    });

    it('keeps earlier picks when this turn has no analysis result', () => {
        expect(mergeAutoSelection(['a', 'b'], null)).toEqual(['a', 'b']);
    });
});
