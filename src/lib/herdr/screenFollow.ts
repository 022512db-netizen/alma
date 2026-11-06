// Where the terminal view looks after a key press. The view mirrors a pane
// herdr sized for its own window, often taller than the view: pinned to the
// bottom, a full-screen picker (Codex's or Claude Code's /resume) showed only
// its key hints under a screenful of blank rows, and arrow keys moved a
// selection the view never showed.

/** How long after a key press a redraw counts as its answer. */
export const FOLLOW_INPUT_MS = 1500;

/** The first and last rows that differ between two frames, or null when none do. */
export function changedRows(prev: readonly string[], next: readonly string[]): [number, number] | null {
    let first = -1;
    let last = -1;
    const n = Math.max(prev.length, next.length);
    for (let i = 0; i < n; i++) {
        if (prev[i] !== next[i]) {
            if (first < 0) first = i;
            last = i;
        }
    }
    return first < 0 ? null : [first, last];
}

/**
 * The scrollTop that brings `top`..`bottom` (px in the content) into a view
 * `height` tall now scrolled to `scrollTop`, moving as little as it can; its
 * top when it is taller than the view. Null when it is in view already.
 */
export function scrollToShow(top: number, bottom: number, scrollTop: number, height: number, margin = 0): number | null {
    if (top >= scrollTop && bottom <= scrollTop + height) return null;
    if (bottom - top + 2 * margin > height || top < scrollTop) return Math.max(0, top - margin);
    return Math.max(0, bottom - height + margin);
}
