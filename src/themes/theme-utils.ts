/**
 * Theme Utilities
 *
 * High-level utilities for theme management in Alma.
 */

import { getTheme, mapBase46ToCSS, applyThemeCSSVariables, clearThemeCSSVariables } from './base46';

/**
 * Apply a base46 theme by name
 * @param themeName - The theme name to apply, or null to clear
 * @returns true if theme was applied, false if theme not found
 */
export function applyBase46Theme(themeName: string | null): boolean {
    if (!themeName) {
        clearThemeCSSVariables();
        return true;
    }

    const theme = getTheme(themeName);
    if (!theme) {
        console.warn(`Theme not found: ${themeName}`);
        return false;
    }

    const cssVars = mapBase46ToCSS(theme);
    applyThemeCSSVariables(cssVars);
    return true;
}

/**
 * Get the theme to apply based on effective mode and settings
 */
export function getActiveThemeName(effectiveTheme: 'light' | 'dark', darkTheme: string | null, lightTheme: string | null): string | null {
    return effectiveTheme === 'dark' ? darkTheme : lightTheme;
}

// Re-export base46 utilities
export { getTheme, getThemeInfo, getDarkThemes, getLightThemes, getAllThemeNames, hasTheme, THEME_LIST } from './base46';

// Re-export types
export type { ThemeInfo, Base46Theme } from './base46';
