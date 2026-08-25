/**
 * How wide the artifact dock renders, and where a floating composer sits
 * beside it. Pure so the rules can be asserted directly — the visual result
 * depends on a live preview, but the arithmetic does not have to.
 */

export interface DockWidthInput {
    /** Focus mode: the preview owns the whole content area. */
    isFocusMode: boolean;
    /** The user's chosen dock width. */
    width: number;
    /** Content area left after the main sidebar and the legacy panel. */
    availableWidth: number;
}

/**
 * In focus mode the dock takes everything available — not "very wide" but the
 * whole area, so a responsive page lays out at the width it would in a real
 * browser instead of collapsing to its narrow breakpoints. Otherwise the
 * user's width applies, clamped so the dock can never exceed the space there is.
 */
export function resolveDockWidth({ isFocusMode, width, availableWidth }: DockWidthInput): number {
    if (isFocusMode) return availableWidth;
    return Math.min(width, availableWidth);
}

/**
 * Left edge for the composer floating over a focus-mode preview: just inside
 * the main sidebar, or the window edge when that sidebar is collapsed.
 */
export function focusComposerLeftEdge(mainSidebarCollapsed: boolean, mainSidebarWidth: number, gutter = 16): number {
    return (mainSidebarCollapsed ? 0 : mainSidebarWidth) + gutter;
}

/** Widest the floating composer gets, whatever the window size. */
export const FOCUS_COMPOSER_MAX_WIDTH = 720;

export interface FocusComposerBox {
    /** Horizontal centre, in window coordinates. */
    centerX: number;
    /** Rendered width. */
    width: number;
}

/**
 * The floating composer is CENTRED over the preview and never spans it.
 * A composer stretched edge to edge stops reading as something laid on top of
 * the page and starts reading as the page's own footer, which is exactly the
 * confusion to avoid when it is floating over someone's UI.
 */
export function focusComposerBox(
    windowWidth: number,
    mainSidebarCollapsed: boolean,
    mainSidebarWidth: number,
    collapsed: boolean
): FocusComposerBox {
    const left = mainSidebarCollapsed ? 0 : mainSidebarWidth;
    const areaWidth = Math.max(0, windowWidth - left);
    const width = collapsed
        ? Math.min(360, Math.max(220, areaWidth * 0.26))
        : Math.min(FOCUS_COMPOSER_MAX_WIDTH, Math.max(320, areaWidth * 0.72));
    return { centerX: left + areaWidth / 2, width };
}
