import { describe, expect, it } from 'vitest';
import { mergeAutoSelection, picksNewAutoSelection } from './autoSelectionOrder';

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

describe('picksNewAutoSelection', () => {
    it('keeps a background-task notice on the earlier picks, so the tool list does not grow', () => {
        expect(picksNewAutoSelection('background-resume')).toBe(false);
        // What the notice turn sends: the earlier picks unchanged, not + TaskOutput.
        const earlier = ['Bash', 'Read', 'Edit'];
        const analysis = picksNewAutoSelection('background-resume') ? ['BashOutput', 'TaskOutput'] : null;
        expect(mergeAutoSelection(earlier, analysis)).toEqual(earlier);
    });

    it('lets turns the user wrote add picks', () => {
        for (const source of [undefined, 'app', 'telegram', 'steering-followup', 'loop', 'goal']) {
            expect(picksNewAutoSelection(source)).toBe(true);
        }
    });
});
