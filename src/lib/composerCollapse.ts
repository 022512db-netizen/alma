/**
 * When a blurred focus-mode composer may shrink back to its pill.
 *
 * This shipped wrong twice, both times for the same reason: the rule was
 * written in terms of WHERE FOCUS WENT. During an opening popover focus is
 * somewhere different in every implementation — still on the trigger, moved
 * into the portalled content, or briefly on <body> — so each guess covered one
 * case and missed the one the user hit. Clicking the model picker collapsed
 * the composer out from under the menu it had just opened.
 *
 * So the rule asks what is observably true instead: is a menu open, is the
 * pointer still on the composer, is there a draft to protect. Focus is used
 * only where it is unambiguous — inside the composer, or nowhere at all.
 */
export interface CollapseInput {
    /** Any portalled overlay is open — a menu, popover or dialog. */
    hasOpenOverlay: boolean;
    /** Focus landed inside the composer itself. */
    activeIsInside: boolean;
    /** Focus went nowhere: <body>, or nothing at all. */
    activeIsNowhere: boolean;
    /** The pointer is resting on the composer. */
    hostHovered: boolean;
    /** There is unsent text the pill would hide. */
    hasDraft: boolean;
    /**
     * The brief window after expanding where the composer refuses pointers, so
     * the tail of the opening click cannot land on the toolbar that just
     * appeared. A click that passes THROUGH the composer blurs the textarea
     * without opening anything — which looks exactly like leaving, and is not.
     * Note this window also suppresses :hover, so hostHovered cannot cover it.
     */
    pointerGuardActive: boolean;
}

export function shouldCollapseComposer({ hasOpenOverlay, activeIsInside, activeIsNowhere, hostHovered, hasDraft, pointerGuardActive }: CollapseInput): boolean {
    if (activeIsInside) return false;
    // A composer that cannot receive pointers cannot have been abandoned by one.
    if (pointerGuardActive) return false;
    // Anything the composer opened is still the composer being used.
    if (hasOpenOverlay) return false;
    if (activeIsNowhere) return false;
    if (hostHovered) return false;
    if (hasDraft) return false;
    return true;
}
