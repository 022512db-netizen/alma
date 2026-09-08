/**
 * The explorer header contains six fixed 24px actions plus its title. Keep the
 * panel wide enough for the controls and a short, single-line title instead of
 * letting flexbox squeeze CJK labels into a vertical stack.
 */
export const EXPLORER_MIN_WIDTH = 216;
export const EXPLORER_MAX_WIDTH = 400;
export const EXPLORER_DEFAULT_WIDTH = 216;

export function clampExplorerWidth(width: number): number {
    return Math.max(EXPLORER_MIN_WIDTH, Math.min(EXPLORER_MAX_WIDTH, width));
}
