/**
 * Split-pane geometry for dropping a thread onto a conversation.
 *
 * A dragged thread hovering the edges of a conversation pane offers to open
 * beside it (left / right), under it or above it as another fully working
 * conversation — its own message list, its own composer. Panes nest the way
 * an editor's do: a pane in a row can still be split top / bottom, which
 * turns that pane into a column of two, and so on as long as the window has
 * room. The middle of a pane offers nothing: the composer nested there takes
 * the drop as an `@` mention, and a drop over the messages themselves would
 * have no clear home.
 */
export type ChatSplitSide = 'left' | 'right' | 'bottom' | 'top';

export const CHAT_SPLIT_SIDES: readonly ChatSplitSide[] = ['left', 'right', 'top', 'bottom'];

/** Which way a container's children line up: `row` side by side, `column` stacked. */
export type ChatSplitAxis = 'row' | 'column';

/** A pane (a thread id) or a container of panes lined up along one axis. */
export type ChatSplitNode = string | ChatSplitBranch;

/**
 * Children in order along the axis (left to right, or top to bottom). Always
 * at least two, and never a child lined up the same way — a branch inside a
 * branch always turns the axis. A tree that shrinks to one pane dissolves.
 */
export interface ChatSplitBranch {
    axis: ChatSplitAxis;
    children: readonly ChatSplitNode[];
    /** Each child's share of the axis, summing to one; equal shares when absent. */
    ratios?: readonly number[];
}

export function isSplitBranch(node: ChatSplitNode): node is ChatSplitBranch {
    return typeof node !== 'string';
}

/** The pane ids under `node`, left to right and top to bottom. */
export function leavesOf(node: ChatSplitNode): string[] {
    return isSplitBranch(node) ? node.children.flatMap(leavesOf) : [node];
}

/** Fraction of the pane's width (or height), from each edge, that reads as "beside" / "above" / "under". */
const EDGE_BAND = 0.3;

export function axisOfSide(side: ChatSplitSide): ChatSplitAxis {
    return side === 'left' || side === 'right' ? 'row' : 'column';
}

/** Whether a pane dropped on `side` lands before (left / top) or after the anchor along the axis. */
export function dropsBefore(side: ChatSplitSide): boolean {
    return side === 'left' || side === 'top';
}

/**
 * The split side a pointer at (x, y) within a `width` × `height` pane asks
 * for, or null in the neutral middle. Each edge's band is the near 30% of
 * the pane; where two bands overlap in a corner, the nearer edge wins. Only
 * the `allowed` sides count, so a side with no room for a pane offers
 * nothing rather than a drop that would do nothing.
 */
export function splitZoneAt(x: number, y: number, width: number, height: number, allowed: readonly ChatSplitSide[] = CHAT_SPLIT_SIDES): ChatSplitSide | null {
    if (width <= 0 || height <= 0) return null;
    if (x < 0 || y < 0 || x > width || y > height) return null;
    const distance: Record<ChatSplitSide, number> = { left: x, right: width - x, top: y, bottom: height - y };
    const band: Record<ChatSplitSide, number> = { left: width * EDGE_BAND, right: width * EDGE_BAND, top: height * EDGE_BAND, bottom: height * EDGE_BAND };
    let best: ChatSplitSide | null = null;
    for (const side of allowed) {
        if (distance[side] >= band[side]) continue;
        if (best === null || distance[side] < distance[best]) best = side;
    }
    return best;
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
