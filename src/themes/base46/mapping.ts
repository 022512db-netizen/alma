/**
 * base46 to Alma CSS Variable Mapping
 *
 * Maps NvChad base46 theme colors to Alma's CSS variables.
 */

import type { Base46Theme } from './types';
import { CSS_VARIABLE_KEYS } from './types';

export type CSSVariables = Record<string, string>;

/**
 * Map a base46 theme to Alma CSS variables
 */
export function mapBase46ToCSS(theme: Base46Theme): CSSVariables {
    const { base_30 } = theme;

    return {
        // Core backgrounds and foregrounds
        '--background': base_30.one_bg,
        '--foreground': base_30.white,

        // Card
        '--card': base_30.black2,
        '--card-foreground': base_30.white,

        // Popover
        '--popover': base_30.black2,
        '--popover-foreground': base_30.white,

        // Primary - using blue as the main accent color
        '--primary': base_30.blue,
        '--primary-foreground': base_30.black,

        // Secondary
        '--secondary': base_30.one_bg2,
        '--secondary-foreground': base_30.white,

        // Muted - use light_grey for better contrast on muted backgrounds
        '--muted': base_30.one_bg3,
        '--muted-foreground': base_30.light_grey,

        // Accent - using green for highlights
        '--accent': base_30.green,
        '--accent-foreground': base_30.black,

        // Destructive - using red for errors/warnings
        '--destructive': base_30.red,
        '--destructive-foreground': base_30.white,

        // Border and input
        '--border': base_30.line,
        '--input': base_30.one_bg2,
        '--ring': `${base_30.blue}40`, // 25% opacity

        // Chart colors
        '--chart-1': base_30.blue,
        '--chart-2': base_30.purple,
        '--chart-3': base_30.yellow,
        '--chart-4': base_30.green,
        '--chart-5': base_30.red,

        // Sidebar
        '--sidebar': base_30.darker_black,
        '--sidebar-foreground': base_30.white,
        '--sidebar-primary': base_30.blue,
        '--sidebar-primary-foreground': base_30.black,
        '--sidebar-accent': base_30.one_bg,
        '--sidebar-accent-foreground': base_30.white,
        '--sidebar-border': base_30.line,
        '--sidebar-ring': base_30.blue,

        // Chat
        '--chat-user-bg': base_30.one_bg2,
        '--chat-user-foreground': base_30.white,
    };
}

/**
 * Apply CSS variables to the document root
 */
export function applyThemeCSSVariables(cssVars: CSSVariables): void {
    const root = document.documentElement;

    Object.entries(cssVars).forEach(([property, value]) => {
        root.style.setProperty(property, value);
    });
}

/**
 * Clear all theme CSS variables (revert to CSS defaults)
 */
export function clearThemeCSSVariables(): void {
    const root = document.documentElement;

    CSS_VARIABLE_KEYS.forEach(key => {
        root.style.removeProperty(key);
    });
}

/**
 * Get preview colors for a theme (for UI display)
 */
export function getThemePreviewColors(theme: Base46Theme): string[] {
    const { base_30 } = theme;
    return [
        base_30.one_bg, // Background
        base_30.blue, // Primary
        base_30.green, // Accent
        base_30.red, // Destructive
        base_30.purple, // Secondary accent
        base_30.white, // Foreground
    ];
}
