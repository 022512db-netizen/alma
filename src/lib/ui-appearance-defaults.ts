// Single source of truth for the UI appearance defaults — the base font size
// and the layout density (+ its density → CSS-custom-property token map).
//
// JS consumers must import from here instead of re-declaring literals:
//   - services/settingsApiService.ts  seeds defaultSettings.ui + clamps fontSize
//   - contexts/ThemeContext.tsx        applies the tokens to :root and caches them
//   - components/settings/UISettings.tsx  the font-size slider + density control
//   - components/ProjectSidebar.tsx     remounts rows when density changes
//
// ⚠️ CROSS-RUNTIME MIRROR — the pre-React first paint CANNOT read this module
// (it runs before the JS bundle and the async settings fetch). Its fallback
// copy therefore lives OUTSIDE of JS, in two places that must be kept in sync
// by hand whenever UI_FONT_SIZE_DEFAULT or DENSITY_TOKENS.compact change here:
//   1. src/index.css  →  :root { --ui-root-font-size + --ui-density-* }
//   2. the FOUC bootstrap <script> in index.html / settings.html
// These mirror the DEFAULT density (UI_DENSITY_DEFAULT) so a fresh install with
// no cached appearance paints the right layout on the very first frame.

export type UIDensity = 'compact' | 'comfortable' | 'spacious';

/** Base UI font size in px, applied as the root `--ui-root-font-size`. */
export const UI_FONT_SIZE_DEFAULT = 13;
export const UI_FONT_SIZE_MIN = 10;
export const UI_FONT_SIZE_MAX = 32;

/** Default layout density for a fresh install / after a settings reset. */
export const UI_DENSITY_DEFAULT: UIDensity = 'compact';

/**
 * Default width of the left (thread) sidebar in px. Seeds
 * `defaultSettings.ui.sidebarWidth`, and is what "reset layout" (a double-click
 * on the divider, the command palette action, the settings button) puts back.
 * The right-hand artifact panel's counterpart is
 * `ARTIFACT_PANEL_DEFAULTS.defaultWidth` in types/artifact.ts.
 */
export const UI_SIDEBAR_WIDTH_DEFAULT = 256;

/**
 * Maps each density to the CSS custom properties that describe its spacing.
 * ThemeContext writes the active density's tokens onto the document root as
 * inline styles, overriding the static `:root` fallback in src/index.css.
 */
export const DENSITY_TOKENS: Record<UIDensity, Record<string, string>> = {
    compact: {
        '--ui-density-line-height': '1.4',
        '--ui-density-card-padding': '1.25rem',
        '--ui-density-card-gap': '1rem',
        '--ui-density-control-height-default': '2.25rem',
        '--ui-density-control-height-sm': '2rem',
        '--ui-density-control-height-lg': '2.5rem',
        '--ui-density-control-padding-x': '0.9rem',
        '--ui-density-control-padding-y': '0.4rem',
        '--ui-density-stack-gap': '0.75rem',
        '--ui-density-control-gap': '0.4rem',
    },
    comfortable: {
        '--ui-density-line-height': '1.5',
        '--ui-density-card-padding': '1.5rem',
        '--ui-density-card-gap': '1.25rem',
        '--ui-density-control-height-default': '2.5rem',
        '--ui-density-control-height-sm': '2.25rem',
        '--ui-density-control-height-lg': '2.75rem',
        '--ui-density-control-padding-x': '1rem',
        '--ui-density-control-padding-y': '0.55rem',
        '--ui-density-stack-gap': '1rem',
        '--ui-density-control-gap': '0.5rem',
    },
    spacious: {
        '--ui-density-line-height': '1.65',
        '--ui-density-card-padding': '1.75rem',
        '--ui-density-card-gap': '1.5rem',
        '--ui-density-control-height-default': '2.75rem',
        '--ui-density-control-height-sm': '2.4rem',
        '--ui-density-control-height-lg': '3rem',
        '--ui-density-control-padding-x': '1.2rem',
        '--ui-density-control-padding-y': '0.75rem',
        '--ui-density-stack-gap': '1.35rem',
        '--ui-density-control-gap': '0.65rem',
    },
};

/** The density token names, shared by everything that caches/replays them. */
export const DENSITY_TOKEN_VARS = Object.keys(DENSITY_TOKENS[UI_DENSITY_DEFAULT]);

/** Clamp a raw font size into the allowed [MIN, MAX] px range. */
export function clampUIFontSize(value: number): number {
    return Math.min(UI_FONT_SIZE_MAX, Math.max(UI_FONT_SIZE_MIN, value));
}
