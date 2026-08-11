/** Board dimensions, kept out of the component file so both it and the window
 *  that sizes itself around it can import them without breaking fast refresh. */

export type MinesweeperLevel = 'beginner' | 'intermediate' | 'expert';

export const MINESWEEPER_LEVELS: Record<MinesweeperLevel, { cols: number; rows: number; mines: number }> = {
    beginner: { cols: 9, rows: 9, mines: 10 },
    intermediate: { cols: 16, rows: 16, mines: 40 },
    expert: { cols: 30, rows: 16, mines: 99 },
};

/** One square, in the original's pixels. */
export const MINESWEEPER_CELL = 16;

/**
 * The 98 bevels, spelled out here rather than read from the theme's
 * --w98-* variables.
 *
 * This runs in its own OS window that outlives the menu it was opened from. If
 * it borrowed the theme tokens and the user switched to a non-retro theme, the
 * variables would resolve to nothing and every border in the window would
 * simply vanish. A program from 1998 looks like one wherever it is standing.
 */
const FACE = '#dfdfdf';
const HIGHLIGHT = '#ffffff';
const SHADOW = '#808080';
const FRAME = '#0a0a0a';

export const W98 = {
    surface: '#c0c0c0',
    navy: '#000080',
    raised: `inset -1px -1px ${FRAME}, inset 1px 1px ${HIGHLIGHT}, inset -2px -2px ${SHADOW}, inset 2px 2px ${FACE}`,
    sunken: `inset -1px -1px ${HIGHLIGHT}, inset 1px 1px ${FRAME}, inset -2px -2px ${FACE}, inset 2px 2px ${SHADOW}`,
    field: `inset -1px -1px ${HIGHLIGHT}, inset 1px 1px ${SHADOW}, inset -2px -2px ${FACE}, inset 2px 2px ${FRAME}`,
} as const;
