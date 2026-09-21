/**
 * Split-pane geometry for dropping a thread onto a conversation.
 *
 * A dragged thread hovering the edges of a conversation pane offers to open
 * beside it (left / right) or under it (bottom) as another fully working
 * conversation — its own message list, its own composer. Panes line up along
 * one axis, side by side or stacked, as many as the window has room for; a
 * later drop inserts next to the pane it lands on instead of replacing
 * anything. The middle of a pane offers nothing: the composer nested there
 * takes the drop as an `@` mention, and a drop over the messages themselves
 * would have no clear home.
 */
export type ChatSplitSide = 'left' | 'right' | 'bottom' | 'top';

/** Which way a group's panes line up: `row` side by side, `column` stacked. */
export type ChatSplitAxis = 'row' | 'column';

/**
 * Threads sharing one window, in order along the axis (left to right, or top
 * to bottom). Always at least two; a group that shrinks below that dissolves.
 */
export interface ChatSplitGroup {
    axis: ChatSplitAxis;
    panes: readonly string[];
    /** Each pane's share of the axis, summing to one; equal shares when absent. */
    ratios?: readonly number[];
}

/** Fraction of the pane's width (or height), from either edge, that reads as "beside". */
const SIDE_BAND = 0.3;
/** Fraction of the pane's height, from the bottom, that reads as "under" in an unsplit pane. */
const BOTTOM_BAND = 0.4;

export function axisOfSide(side: ChatSplitSide): ChatSplitAxis {
    return side === 'left' || side === 'right' ? 'row' : 'column';
}

/** Whether a pane dropped on `side` lands before (left / top) or after the anchor along the axis. */
export function dropsBefore(side: ChatSplitSide): boolean {
    return side === 'left' || side === 'top';
}

/**
 * The split side a pointer at (x, y) within a `width` × `height` pane asks
 * for, or null in the neutral middle. An unsplit pane offers left, right and
 * bottom (the sides win in the lower corners); a pane already in a group only
 * offers the two ends along that group's axis, since panes line up one way.
 */
export function splitZoneAt(x: number, y: number, width: number, height: number, axis: ChatSplitAxis | null = null): ChatSplitSide | null {
    if (width <= 0 || height <= 0) return null;
    if (x < 0 || y < 0 || x > width || y > height) return null;
    if (axis === 'column') {
        if (y < height * SIDE_BAND) return 'top';
        if (y > height * (1 - SIDE_BAND)) return 'bottom';
        return null;
    }
    if (x < width * SIDE_BAND) return 'left';
    if (x > width * (1 - SIDE_BAND)) return 'right';
    if (axis === null && y > height * (1 - BOTTOM_BAND)) return 'bottom';
    return null;
}

/** How many panes of at least `minPx` fit along `totalPx`; never fewer than two, so a split always opens. */
export function maxPanesFor(totalPx: number, minPx: number): number {
    if (!Number.isFinite(totalPx) || totalPx <= 0 || minPx <= 0) return 2;
    return Math.max(2, Math.floor(totalPx / minPx));
}

/**
 * Which of `count` panes a window with room for `capacity` shows, as a
 * `[start, end)` range that always holds the routed pane at `routedIndex`:
 * the first panes when it is among them, else the run ending on it. The
 * group itself is untouched; the rest come back when there is room again.
 */
export function visiblePaneRange(count: number, routedIndex: number, capacity: number): [number, number] {
    if (count <= capacity) return [0, count];
    const routed = Math.min(Math.max(routedIndex, 0), count - 1);
    const start = Math.max(0, routed - capacity + 1);
    return [start, Math.min(count, start + capacity)];
}

export function equalRatios(count: number): number[] {
    return Array.from({ length: count }, () => 1 / count);
}

/** `ratios` when it is a valid share list for `count` panes, else equal shares. */
export function normalizeRatios(ratios: readonly number[] | undefined, count: number): number[] {
    if (!ratios || ratios.length !== count) return equalRatios(count);
    if (!ratios.every(r => Number.isFinite(r) && r > 0)) return equalRatios(count);
    const sum = ratios.reduce((acc, r) => acc + r, 0);
    if (sum <= 0) return equalRatios(count);
    return ratios.map(r => r / sum);
}

/**
 * The shares after the divider between pane `index` and `index + 1` moves by
 * `delta` (a fraction of the axis, positive toward the end). Only those two
 * panes change; neither may shrink under `minPx` of `totalPx`, and when the
 * pair cannot fit two minimums the divider does not move at all.
 */
export function resizeSplitRatios(ratios: readonly number[], index: number, delta: number, totalPx: number, minPx: number): number[] {
    if (index < 0 || index + 1 >= ratios.length || !Number.isFinite(delta)) return [...ratios];
    const pair = ratios[index] + ratios[index + 1];
    const min = totalPx > 0 ? minPx / totalPx : 0;
    if (pair < min * 2) return [...ratios];
    const first = Math.min(pair - min, Math.max(min, ratios[index] + delta));
    return ratios.map((r, i) => (i === index ? first : i === index + 1 ? pair - first : r));
}
