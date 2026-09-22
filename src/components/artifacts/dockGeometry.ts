/**
 * How wide the artifact dock renders, and where a floating composer sits
 * beside it. Pure so the rules can be asserted directly — the visual result
 * depends on a live preview, but the arithmetic does not have to.
 */

/**
 * Manual (drag) sizing must always leave a usable chat column: covering the
 * conversation completely is FOCUS MODE's job, one click away — an unbounded
 * drag just buried the composer under the dock (user report). 360px keeps the
 * composer and a readable message column.
 */
export const MIN_CHAT_COLUMN_WIDTH = 360;

/**
 * With the main sidebar collapsed its floating chrome (collapse / search /
 * new-chat, plus mac traffic lights) still occupies the top-left — reserve
 * room so the dock's header can never sit on top of it.
 */
export const COLLAPSED_CHROME_RESERVE = 190;

export interface DockMaxWidthInput {
    windowWidth: number;
    sidebarCollapsed: boolean;
    mainSidebarWidth: number;
    /** Width occupied by the legacy artifact panel (0 when closed). */
    panelWidth: number;
}

/**
 * THE clamp for manually-sized (non-focus) docks. Render and drag previously
 * used two different formulas (drag reserved the collapsed chrome, render did
 * not), so a width stored while the sidebar was expanded rendered over the
 * chrome after collapsing it. Pure — tested.
 */
export function dockManualMaxWidth({ windowWidth, sidebarCollapsed, mainSidebarWidth, panelWidth }: DockMaxWidthInput): number {
    const leftReserve = (sidebarCollapsed ? COLLAPSED_CHROME_RESERVE : mainSidebarWidth) + MIN_CHAT_COLUMN_WIDTH;
    const max = windowWidth - leftReserve - panelWidth;
    // Tiny windows: never clamp below what fits at all, but keep it positive.
    return Math.max(Math.min(300, Math.max(0, windowWidth - panelWidth)), max);
}

/**
 * The chat column opening the dock should leave standing without the window
 * growing. Wider than the drag floor (MIN_CHAT_COLUMN_WIDTH): that one is what
 * a person may choose to squeeze to; this is what opening a panel may impose
 * on them unasked.
 */
export const COMFORT_CHAT_COLUMN_WIDTH = 560;

export interface DockOpenWindowInput {
    /** Main sidebar's occupied width (0 when collapsed). */
    sidebarOccupied: number;
    /** The dock width the person chose. */
    dockWidth: number;
    /** Narrowest the dock renders. */
    dockMinWidth: number;
    /** Width taken by the legacy artifact panel (0 when closed). */
    panelWidth: number;
}

/**
 * Window width at which opening the dock leaves a comfortable chat column.
 * Below it, the window asks main to grow (Discord: a narrow window with the
 * dock opened squeezed the conversation into a sliver).
 */
export function windowWidthForDockOpen({ sidebarOccupied, dockWidth, dockMinWidth, panelWidth }: DockOpenWindowInput): number {
    const chatReserve = sidebarOccupied > 0 ? COMFORT_CHAT_COLUMN_WIDTH : COMFORT_CHAT_COLUMN_WIDTH + COLLAPSED_CHROME_RESERVE / 2;
    return Math.round(sidebarOccupied + chatReserve + Math.max(dockWidth, dockMinWidth) + panelWidth);
}

export interface DockWidthInput {
    /** Focus mode: the preview owns the whole content area. */
    isFocusMode: boolean;
    /** The user's chosen dock width. */
    width: number;
    /** Content area left after the main sidebar and the legacy panel. */
    availableWidth: number;
    /** Manual-size ceiling (dockManualMaxWidth); defaults to availableWidth. */
    manualMaxWidth?: number;
}

/**
 * In focus mode the dock takes everything available — not "very wide" but the
 * whole area, so a responsive page lays out at the width it would in a real
 * browser instead of collapsing to its narrow breakpoints. Otherwise the
 * user's width applies, clamped to the manual ceiling (which always leaves a
 * chat column standing).
 */
export function resolveDockWidth({ isFocusMode, width, availableWidth, manualMaxWidth }: DockWidthInput): number {
    if (isFocusMode) return availableWidth;
    return Math.min(width, manualMaxWidth ?? availableWidth);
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
export function focusComposerBox(windowWidth: number, mainSidebarCollapsed: boolean, mainSidebarWidth: number, collapsed: boolean): FocusComposerBox {
    const left = mainSidebarCollapsed ? 0 : mainSidebarWidth;
    const areaWidth = Math.max(0, windowWidth - left);
    const width = collapsed ? Math.min(360, Math.max(220, areaWidth * 0.26)) : Math.min(FOCUS_COMPOSER_MAX_WIDTH, Math.max(320, areaWidth * 0.72));
    return { centerX: left + areaWidth / 2, width };
}

/**
 * How close to the bottom edge the pointer must come before the floating
 * composer's controls appear. 48px matches the activation band the ChatGPT
 * desktop app arms for the same interaction — near enough that reaching for
 * the composer reveals it, far enough that crossing the page does not.
 */
export const FOCUS_REVEAL_BAND_PX = 48;

/**
 * How far past the composer's own edges the reveal zone reaches. The zone is
 * the composer's neighbourhood, not the whole bottom edge: a pointer resting
 * in the far corner of a page is not reaching for anything.
 */
export const FOCUS_REVEAL_SIDE_PAD_PX = 64;

export interface RevealZoneInput {
    /** Pointer position, in the same coordinate space as `centerX`/`height`. */
    x: number;
    y: number;
    /** Height of that coordinate space (window or page viewport). */
    viewportHeight: number;
    /** Horizontal centre of the composer, same space. */
    centerX: number;
    /** Composer width — the zone is this, plus padding on each side. */
    width: number;
    band?: number;
    sidePad?: number;
}

/** Whether a pointer is close enough to the composer to be reaching for it. */
export function pointerInRevealZone({
    x,
    y,
    viewportHeight,
    centerX,
    width,
    band = FOCUS_REVEAL_BAND_PX,
    sidePad = FOCUS_REVEAL_SIDE_PAD_PX,
}: RevealZoneInput): boolean {
    if (viewportHeight - y > band) return false;
    return Math.abs(x - centerX) <= width / 2 + sidePad;
}

/** How much of a hidden composer stays on screen to grab. */
export const FOCUS_COMPOSER_PEEK_PX = 18;

/**
 * A tucked composer is not just lowered, it is narrowed: what remains is a
 * small tab, not the top edge of a full-width bar. A bar-width sliver still
 * reads as a bar someone half-closed; a tab reads as a thing to pull up.
 */
export const FOCUS_COMPOSER_TUCKED_WIDTH = 88;

/** How far the handle sits behind the composer when nobody is reaching for it. */
export const FOCUS_HANDLE_TUCK_PX = 22;

/** How far below the composer the revealed handle reaches. */
export const FOCUS_HANDLE_DROP_PX = 24;

/**
 * The floating composer's distance from the window bottom. It has to clear the
 * handle's full travel, or the control slides out of the window instead of out
 * from behind the composer — the gap is not decoration, it is the room the
 * handle needs.
 */
export const FOCUS_COMPOSER_BOTTOM_PX = FOCUS_HANDLE_DROP_PX + 12;

export interface FocusRevealInput {
    /** The pointer is inside the bottom band (page or chrome). */
    pointerNearBottom: boolean;
    /** The composer holds focus — the user is mid-thought, never take it away. */
    composerFocused: boolean;
    /** The user tucked the composer away with the handle. */
    userHidden: boolean;
}

/**
 * Whether the floating composer sits at its resting place.
 *
 * The composer is NOT a proximity-revealed thing: it is simply there, the way
 * a composer is. Only an explicit tuck takes it away — and a tuck STAYS. The
 * tab sits on the window's bottom edge, so lifting on proximity would mean any
 * trip near the edge undoes the thing the user just asked for. The way back is
 * the tab itself, which is one click and always there.
 */
export function focusComposerRevealed({ composerFocused, userHidden }: FocusRevealInput): boolean {
    return !userHidden || composerFocused;
}

/**
 * Whether the handle has slid out from behind the composer.
 *
 * At rest it hides behind the composer's own bottom edge, showing a sliver —
 * enough to be discoverable, not enough to be a second control parked over
 * someone's page. Coming near slides it out; leaving slides it back.
 */
export function focusHandleRevealed({ pointerNearBottom, composerFocused }: Pick<FocusRevealInput, 'pointerNearBottom' | 'composerFocused'>): boolean {
    return pointerNearBottom || composerFocused;
}

/**
 * How far down a hidden composer slides. It stops short of its own height so a
 * tab is left to reach for — a control that leaves nothing behind reads as a
 * control that removed itself permanently.
 */
export function focusComposerHiddenOffset(height: number, peek = FOCUS_COMPOSER_PEEK_PX): number {
    if (!Number.isFinite(height) || height <= 0) return 0;
    return Math.max(0, height - peek);
}

/**
 * A tucked composer's travel when nobody is near the bottom edge: all the way
 * out of the window, peek included. The tab is not a permanent fixture — it is
 * what proximity brings back, so with no one reaching for it there is nothing
 * on the page at all.
 */
export function focusComposerAwayTranslate(height: number, bottomInset = FOCUS_COMPOSER_BOTTOM_PX): number {
    if (!Number.isFinite(height) || height <= 0) return bottomInset;
    // A few extra pixels so a drop shadow does not hang over the edge.
    return bottomInset + height + 8;
}

/**
 * The full travel of a tuck: past its own height AND past the gap it floats
 * above, so the tab ends up cut off by the window edge rather than hovering
 * a few pixels over it. Something parked just above the edge still reads as
 * floating; something the edge clips reads as put away.
 */
export function focusComposerTuckTranslate(height: number, bottomInset = FOCUS_COMPOSER_BOTTOM_PX, peek = FOCUS_COMPOSER_PEEK_PX): number {
    return bottomInset + focusComposerHiddenOffset(height, peek);
}

/**
 * How far the pointer must travel before the composer accepts pointers again
 * after expanding. Big enough to ignore the jitter of a hand resting on a
 * mouse, small enough that a deliberate move to a button lands immediately.
 */
export const COMPOSER_REARM_DISTANCE_PX = 24;

/**
 * How long that guard may last at most. Long enough to swallow the tail of the
 * click that opened the composer, short enough that it is gone before the next
 * one — a guard that waits for movement instead sat there until the user
 * happened to move, eating whatever they clicked first.
 */
export const COMPOSER_REARM_TIMEOUT_MS = 150;
