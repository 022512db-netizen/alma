/**
 * The bug these tests exist for: clicking the model picker in the focus-mode
 * composer shrank the composer to a pill — closing the menu the click had just
 * opened. Reported three times.
 */
import { describe, it, expect } from 'vitest';
import { shouldCollapseComposer, type CollapseInput } from './composerCollapse';

const away: CollapseInput = {
    hasOpenOverlay: false,
    activeIsInside: false,
    hostHovered: false,
    hasDraft: false,
    pointerGuardActive: false,
};

describe('shouldCollapseComposer', () => {
    it('collapses when the user has genuinely left an empty composer', () => {
        expect(shouldCollapseComposer(away)).toBe(true);
    });

    it('never collapses while a menu the composer opened is on screen', () => {
        expect(shouldCollapseComposer({ ...away, hasOpenOverlay: true })).toBe(false);
    });

    it('collapses when the user clicks inert background — the plainest way of leaving', () => {
        // Focus lands on <body> here, exactly as it does while a popover opens.
        // Which is why "focus is on body" cannot be the signal: guarding on it
        // made clicking outside the composer do nothing at all.
        expect(shouldCollapseComposer(away)).toBe(true);
    });

    it('does not collapse under a pointer still resting on it', () => {
        expect(shouldCollapseComposer({ ...away, hostHovered: true })).toBe(false);
    });

    it('never hides unsent text behind a pill', () => {
        expect(shouldCollapseComposer({ ...away, hasDraft: true })).toBe(false);
    });

    it('stays open while focus is inside it, whatever else is true', () => {
        expect(shouldCollapseComposer({ hasOpenOverlay: true, activeIsInside: true, hostHovered: false, hasDraft: true, pointerGuardActive: false })).toBe(
            false
        );
    });

    it('ignores a blur caused by a click passing through a composer that cannot receive it', () => {
        // The reported sequence: expand, click the model picker immediately.
        // The guard was still up, so the click went through instead of opening
        // the menu — and the composer collapsed under it. Note hostHovered is
        // false here on purpose: pointer-events:none suppresses :hover too.
        expect(shouldCollapseComposer({ ...away, pointerGuardActive: true })).toBe(false);
    });

    it('the model-picker case: menu open, focus moved out of the composer, pointer over the menu', () => {
        expect(shouldCollapseComposer({ ...away, hasOpenOverlay: true })).toBe(false);
    });
});
