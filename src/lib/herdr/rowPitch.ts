// How far apart the terminal view's rows are. A run's background painted as
// an inline background covers only the font's content area, shorter than a
// 1.25 line, and a pitch that falls between device pixels (13px × 1.25 at a
// 1.25 or 1.5 scale) puts every row edge on a half pixel: a painted screen
// came out striped between rows (Discord: xunflash, KDE Wayland). Rows sit a
// whole number of device pixels apart and paint their backgrounds the full
// height of the row.

/** A row's height per point of font size. */
export const LINE_HEIGHT = 1.25;

/** The row pitch in CSS px for a font size: LINE_HEIGHT of it, rounded to whole device pixels. */
export function rowPitch(fontSize: number, dpr: number): number {
    const scale = Number.isFinite(dpr) && dpr > 0 ? dpr : 1;
    return Math.max(1, Math.round(fontSize * LINE_HEIGHT * scale)) / scale;
}

/** The display's device pixels per CSS px, and a call whenever it changes (a move to another screen, a zoom). */
export function watchDevicePixelRatio(onChange: (dpr: number) => void): () => void {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return () => {};
    let query: MediaQueryList | null = null;
    const listen = () => {
        query?.removeEventListener('change', changed);
        query = window.matchMedia(`(resolution: ${window.devicePixelRatio || 1}dppx)`);
        query.addEventListener('change', changed);
    };
    const changed = () => {
        listen();
        onChange(window.devicePixelRatio || 1);
    };
    listen();
    return () => query?.removeEventListener('change', changed);
}
