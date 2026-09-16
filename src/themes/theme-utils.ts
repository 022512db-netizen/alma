/**
 * Theme Utilities
 *
 * High-level utilities for theme management in Alma.
 * Supports both built-in base46 themes and custom user themes.
 *
 * Theme naming convention:
 * - Built-in themes: "onedark", "catppuccin", etc.
 * - Custom themes: "custom:my-theme-name" (prefixed with "custom:")
 */

import { getTheme, mapBase46ToCSS, applyThemeCSSVariables, clearThemeCSSVariables } from './base46';
import type { Base46Theme } from './base46/types';
import { generateShikiTheme, getSyntaxCSSVariables } from './base46/shiki-theme';
import { registerTheme, setDarkTheme, setLightTheme, resetThemes } from '@/lib/shikiHighlighter';
import type { CustomTheme } from '@/services/customThemesApiClient';
import { ensureRetroThemeCSS, isRetroTheme, primeRetroThemeCSS } from './retro-css';

// Custom theme prefix
export const CUSTOM_THEME_PREFIX = 'custom:';

/**
 * Check if a theme name is a custom theme
 */
export function isCustomTheme(themeName: string | null): boolean {
    return themeName?.startsWith(CUSTOM_THEME_PREFIX) ?? false;
}

/**
 * Get the custom theme ID from a prefixed theme name
 */
export function getCustomThemeId(themeName: string): string {
    return themeName.replace(CUSTOM_THEME_PREFIX, '');
}

/**
 * Create a prefixed theme name for a custom theme
 */
export function createCustomThemeName(name: string): string {
    return `${CUSTOM_THEME_PREFIX}${name}`;
}

/**
 * Convert CustomTheme to Base46Theme
 */
export function customThemeToBase46(customTheme: CustomTheme): Base46Theme {
    return {
        name: customTheme.name,
        type: customTheme.type,
        base_30: customTheme.base30,
        base_16: customTheme.base16,
    };
}

// Cache for custom themes
let customThemesCache: Map<string, CustomTheme> = new Map();

/**
 * Set the custom themes cache (called from ThemeContext)
 */
export function setCustomThemesCache(themes: CustomTheme[]): void {
    customThemesCache = new Map(themes.map(t => [t.name, t]));
}

/**
 * Get a custom theme from cache
 */
export function getCustomThemeFromCache(name: string): CustomTheme | null {
    return customThemesCache.get(name) ?? null;
}

/**
 * Get a theme (built-in or custom) by name
 */
function getThemeByName(themeName: string): Base46Theme | null {
    if (isCustomTheme(themeName)) {
        const customThemeName = getCustomThemeId(themeName);
        const customTheme = getCustomThemeFromCache(customThemeName);
        return customTheme ? customThemeToBase46(customTheme) : null;
    }
    return getTheme(themeName);
}

/**
 * Apply a base46 theme by name (for a specific mode)
 * @param themeName - The theme name to apply, or null to clear
 * @param mode - 'dark' or 'light' mode
 * @returns true if theme was applied, false if theme not found
 */
export async function applyBase46ThemeForMode(themeName: string | null, mode: 'dark' | 'light'): Promise<boolean> {
    if (!themeName) {
        // Reset to default Shiki theme
        if (mode === 'dark') {
            setDarkTheme('one-dark-pro');
        } else {
            setLightTheme('one-light');
        }
        return true;
    }

    const theme = getThemeByName(themeName);
    if (!theme) {
        console.warn(`Theme not found: ${themeName}`);
        return false;
    }

    // Generate and register Shiki theme
    const shikiTheme = generateShikiTheme(theme);
    await registerTheme(shikiTheme);

    // Set as active theme for the mode
    const shikiThemeName = isCustomTheme(themeName) ? `base46-custom-${getCustomThemeId(themeName)}` : `base46-${themeName}`;
    if (mode === 'dark') {
        setDarkTheme(shikiThemeName);
    } else {
        setLightTheme(shikiThemeName);
    }

    return true;
}

/**
 * Apply a base46 theme by name (UI only, for current effective mode)
 * @param themeName - The theme name to apply, or null to clear
 * @returns true if theme was applied, false if theme not found
 */
export function applyBase46Theme(themeName: string | null): boolean {
    if (!themeName) {
        clearThemeCSSVariables();
        clearSyntaxCSSVariables();
        setActiveThemeAttribute(null);
        return true;
    }

    const theme = getThemeByName(themeName);
    if (!theme) {
        console.warn(`Theme not found: ${themeName}`);
        return false;
    }

    const cssVars = mapBase46ToCSS(theme);
    applyThemeCSSVariables(cssVars);
    setActiveThemeAttribute(themeName);

    // Also apply syntax highlighting CSS variables as fallback
    const syntaxVars = getSyntaxCSSVariables(theme);
    applySyntaxCSSVariables(syntaxVars);

    return true;
}

/**
 * Mirror the active base46 theme name onto the root element so themes can
 * ship structural CSS beyond color variables (e.g. the Windows 98 theme's
 * bevels in src/themes/win98.css, scoped to [data-base46-theme='win98']).
 * Inert for every theme that has no matching scoped stylesheet.
 */
function setActiveThemeAttribute(themeName: string | null): void {
    const root = document.documentElement;
    if (themeName) {
        // The retro sheets are not part of index.css; pull them in the first
        // time one of those themes goes active (no-op afterwards).
        if (isRetroTheme(themeName)) void ensureRetroThemeCSS();
        root.setAttribute('data-base46-theme', themeName);
    } else {
        root.removeAttribute('data-base46-theme');
    }
}

/**
 * Apply syntax highlighting CSS variables
 */
function applySyntaxCSSVariables(vars: Record<string, string>): void {
    const root = document.documentElement;
    Object.entries(vars).forEach(([property, value]) => {
        root.style.setProperty(property, value);
    });
}

/**
 * Clear syntax highlighting CSS variables
 */
function clearSyntaxCSSVariables(): void {
    const root = document.documentElement;
    const syntaxVars = [
        '--syntax-bg',
        '--syntax-fg',
        '--syntax-comment',
        '--syntax-variable',
        '--syntax-constant',
        '--syntax-string',
        '--syntax-regex',
        '--syntax-function',
        '--syntax-keyword',
        '--syntax-class',
        '--syntax-tag',
        '--syntax-attribute',
        '--syntax-selection',
    ];
    syntaxVars.forEach(key => {
        root.style.removeProperty(key);
    });
}

/**
 * Reset all syntax theme settings to defaults
 */
export function resetSyntaxThemes(): void {
    resetThemes();
    clearSyntaxCSSVariables();
}

/**
 * Get the theme to apply based on effective mode and settings
 */
export function getActiveThemeName(effectiveTheme: 'light' | 'dark', darkTheme: string | null, lightTheme: string | null): string | null {
    return effectiveTheme === 'dark' ? darkTheme : lightTheme;
}

// Re-export base46 utilities
export { getTheme, getThemeInfo, getDarkThemes, getLightThemes, getAllThemeNames, hasTheme, THEME_LIST, clearThemeCSSVariables } from './base46';

// Re-export types
export type { ThemeInfo, Base46Theme } from './base46';

/**
 * Apply plugin theme CSS variables
 */
export function applyPluginThemeCSSVariables(cssVariables: Record<string, string>): void {
    const root = document.documentElement;
    Object.entries(cssVariables).forEach(([property, value]) => {
        root.style.setProperty(property, value);
    });
}

/**
 * Clear plugin theme CSS variables
 */
export function clearPluginThemeCSSVariables(): void {
    clearThemeCSSVariables();
    clearSyntaxCSSVariables();
    setActiveThemeAttribute(null);
}

// Kick off the retro stylesheets for a cached retro theme as early as this
// module is evaluated (every window's ThemeProvider imports it).
primeRetroThemeCSS();
