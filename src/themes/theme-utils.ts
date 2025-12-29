/**
 * Theme Utilities
 *
 * High-level utilities for theme management in Alma.
 */

import { getTheme, mapBase46ToCSS, applyThemeCSSVariables, clearThemeCSSVariables } from './base46';
import { generateShikiTheme, getSyntaxCSSVariables } from './base46/shiki-theme';
import { registerTheme, setDarkTheme, setLightTheme, resetThemes } from '@/lib/shikiHighlighter';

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

    const theme = getTheme(themeName);
    if (!theme) {
        console.warn(`Theme not found: ${themeName}`);
        return false;
    }

    // Generate and register Shiki theme
    const shikiTheme = generateShikiTheme(theme);
    await registerTheme(shikiTheme);

    // Set as active theme for the mode
    const shikiThemeName = `base46-${themeName}`;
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
        return true;
    }

    const theme = getTheme(themeName);
    if (!theme) {
        console.warn(`Theme not found: ${themeName}`);
        return false;
    }

    const cssVars = mapBase46ToCSS(theme);
    applyThemeCSSVariables(cssVars);

    // Also apply syntax highlighting CSS variables as fallback
    const syntaxVars = getSyntaxCSSVariables(theme);
    applySyntaxCSSVariables(syntaxVars);

    return true;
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
export { getTheme, getThemeInfo, getDarkThemes, getLightThemes, getAllThemeNames, hasTheme, THEME_LIST } from './base46';

// Re-export types
export type { ThemeInfo, Base46Theme } from './base46';
