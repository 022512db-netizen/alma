// The grid a herdr screen view holds whole, sent to the host on the screen
// socket as {"type":"size","cols":C,"rows":R}: the host holds the pane at
// that size while the view is open (herdr/hold-park.ts on the server). A
// view that never sent it left the pane at herdr-core's 200 columns, so
// Claude Code drew 200-column lines that the view showed wrapped or shrunk
// (Discord: tangcuyu, a paired computer's Alma opened from Settings →
// Remote access). The native desktop's hdtGrid (hdt_grid.go) is the same.

import { rowPitch } from './rowPitch';

/** The most cells a side the view asks a pane for. */
const GRID_MAX = 1000;
/** The size fit mode never goes past, either way (ScreenView's fitSize). */
const FIT_MIN = 5;
const FIT_MAX = 22;

/**
 * Columns are what `viewport` (the text's width) takes at the user's font
 * size; rows what fits in `height` (the text's height, padding taken off)
 * at the row pitch the view draws them at, which in fit mode is the size
 * that fills the width with those columns. Null when the view isn't laid
 * out yet or has no room for a terminal.
 */
export function screenGrid(viewport: number, height: number, fontSize: number, cell: number, dpr: number, fit: boolean): { cols: number; rows: number } | null {
    if (!(viewport > 0 && height > 0 && fontSize > 0 && cell > 0)) return null;
    // A hair of slack: a width or height that is exactly n cells is n.
    const slack = 1e-3;
    const cols = Math.floor(viewport / (fontSize * cell) + slack);
    if (cols < 2) return null;
    const size = fit ? Math.min(FIT_MAX, Math.max(FIT_MIN, viewport / (cols * cell))) : fontSize;
    const rows = Math.floor(height / rowPitch(size, dpr) + slack);
    if (rows < 2) return null;
    return { cols: Math.min(cols, GRID_MAX), rows: Math.min(rows, GRID_MAX) };
}
