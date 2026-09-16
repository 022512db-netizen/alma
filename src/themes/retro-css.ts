/**
 * On-demand loader for the retro-Windows stylesheets (src/themes/retro.css).
 *
 * The retro chrome is pure CSS keyed off `<html data-base46-theme>`, but the
 * sheets are expensive to keep resident under any other theme (see the header
 * comment in retro.css), so they are only injected once a retro theme is
 * actually activated — and never removed again in that session.
 */

export const RETRO_THEME_NAMES: readonly string[] = ['win98', 'winxp', 'longhorn', 'longhorn-dark'];

export function isRetroTheme(themeName: string | null | undefined): boolean {
    return !!themeName && RETRO_THEME_NAMES.includes(themeName);
}

let retroCssLoad: Promise<void> | null = null;

/** Inject the retro stylesheets (idempotent; resolves once they are in the document). */
export function ensureRetroThemeCSS(): Promise<void> {
    if (!retroCssLoad) {
        retroCssLoad = import('./retro.css').then(
            () => undefined,
            error => {
                retroCssLoad = null;
                console.error('Failed to load retro theme CSS', error);
            }
        );
    }
    return retroCssLoad;
}

/**
 * The FOUC bootstrap in index.html/settings.html replays the cached theme
 * attribute before any module runs; start fetching the sheets right away so a
 * retro user is not left with flat chrome until settings load.
 */
export function primeRetroThemeCSS(): void {
    if (typeof document === 'undefined') return;
    if (isRetroTheme(document.documentElement.getAttribute('data-base46-theme'))) {
        void ensureRetroThemeCSS();
    }
}
