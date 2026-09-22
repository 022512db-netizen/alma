/**
 * Growing the window when a side panel opens into a window too narrow for it.
 *
 * Opening the artifact dock in a window sized for just the main sidebar and
 * the conversation squeezed the chat column to a sliver (Discord: "窗口拉到
 * 比较窄…再打开右侧边栏就会让窗口很难看"). The renderer knows how wide the
 * layout needs to be; main grows the window toward the right, sliding it left
 * only as far as the screen edge requires, and never past the work area. The
 * size it grew from is remembered so closing the panel puts the window back —
 * but only while the window is still exactly where we left it: a window the
 * person moved or resized since is theirs, not ours to undo.
 */

export interface Rect {
    x: number;
    y: number;
    width: number;
    height: number;
}

/** Bounds that make the window at least `requiredWidth` wide, or null when nothing should change. */
export function planWidenBounds(bounds: Rect, workArea: Rect, requiredWidth: number): Rect | null {
    const target = Math.min(Math.round(requiredWidth), workArea.width);
    if (!Number.isFinite(target) || target <= bounds.width) return null;
    const rightLimit = workArea.x + workArea.width;
    // Keep the left edge where it is; only slide left what would cross the right edge.
    const x = Math.max(workArea.x, Math.min(bounds.x, rightLimit - target));
    return { x, y: bounds.y, width: target, height: bounds.height };
}

export function sameRect(a: Rect, b: Rect, tolerance = 2): boolean {
    return (
        Math.abs(a.x - b.x) <= tolerance &&
        Math.abs(a.y - b.y) <= tolerance &&
        Math.abs(a.width - b.width) <= tolerance &&
        Math.abs(a.height - b.height) <= tolerance
    );
}
