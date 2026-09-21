/**
 * Split-pane geometry for dropping a thread onto a conversation.
 *
 * A dragged thread hovering the edges of a conversation pane offers to open
 * beside it (left / right) or under it (bottom) as a second, fully working
 * conversation — its own message list, its own composer. The middle of the
 * pane offers nothing: the composer nested there takes the drop as an `@`
 * mention, and a drop over the messages themselves would have no clear home.
 */
export type ChatSplitSide = 'left' | 'right' | 'bottom' | 'top';

/** The sides a drop can ask for; `top` only ever comes from mirroring a remembered pairing. */
export type ChatSplitDropSide = Exclude<ChatSplitSide, 'top'>;

export interface ChatSplit {
    threadId: string;
    side: ChatSplitSide;
}

/** Fraction of the pane's width, from either edge, that reads as "beside". */
const SIDE_BAND = 0.3;
/** Fraction of the pane's height, from the bottom, that reads as "under". */
const BOTTOM_BAND = 0.4;

/**
 * The split side a pointer at (x, y) within a `width` × `height` pane asks
 * for, or null in the neutral middle. Sides win over the bottom so the lower
 * corners stay reachable as left / right.
 */
export function splitZoneAt(x: number, y: number, width: number, height: number): ChatSplitDropSide | null {
    if (width <= 0 || height <= 0) return null;
    if (x < 0 || y < 0 || x > width || y > height) return null;
    if (x < width * SIDE_BAND) return 'left';
    if (x > width * (1 - SIDE_BAND)) return 'right';
    if (y > height * (1 - BOTTOM_BAND)) return 'bottom';
    return null;
}

/**
 * The next split after dropping `threadId` on `side` of a pane that shows
 * `paneThreadId`. Dropping a thread on itself is a no-op (returns `current`).
 */
export function splitAfterDrop(current: ChatSplit | null, paneThreadId: string | undefined, threadId: string, side: ChatSplitSide): ChatSplit | null {
    if (!threadId || threadId === paneThreadId) return current;
    if (current && current.threadId === threadId && current.side === side) return current;
    return { threadId, side };
}

/** Clamp a divider ratio so neither pane collapses below `minPx`. */
export function clampSplitRatio(ratio: number, totalPx: number, minPx: number): number {
    if (!Number.isFinite(ratio)) return 0.5;
    if (totalPx <= minPx * 2) return 0.5;
    const min = minPx / totalPx;
    return Math.min(1 - min, Math.max(min, ratio));
}
