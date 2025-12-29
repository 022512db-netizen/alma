/**
 * base46 Theme Types
 *
 * Based on NvChad's base46 theme structure:
 * - base_30: 30 colors for UI elements
 * - base_16: 16 colors for syntax highlighting (Base16 spec)
 */

export interface Base30Colors {
    white: string;
    darker_black: string;
    black: string;
    black2: string;
    one_bg: string;
    one_bg2: string;
    one_bg3: string;
    grey: string;
    grey_fg: string;
    grey_fg2: string;
    light_grey: string;
    red: string;
    baby_pink: string;
    pink: string;
    line: string;
    green: string;
    vibrant_green: string;
    nord_blue: string;
    blue: string;
    yellow: string;
    sun: string;
    purple: string;
    dark_purple: string;
    teal: string;
    orange: string;
    cyan: string;
    statusline_bg: string;
    lightbg: string;
    pmenu_bg: string;
    folder_bg: string;
}

export interface Base16Colors {
    base00?: string; // Default Background
    base01?: string; // Lighter Background
    base02?: string; // Selection Background
    base03?: string; // Comments, Invisibles
    base04?: string; // Dark Foreground
    base05?: string; // Default Foreground
    base06?: string; // Light Foreground
    base07?: string; // Light Background
    base08?: string; // Variables, XML Tags
    base09?: string; // Integers, Boolean, Constants
    base0A?: string; // Classes, Search Text Background
    base0B?: string; // Strings
    base0C?: string; // Support, Regex
    base0D?: string; // Functions, Methods
    base0E?: string; // Keywords, Storage
    base0F?: string; // Deprecated, Opening/Closing Tags
}

export interface Base46Theme {
    name: string;
    type: 'dark' | 'light';
    base_30: Base30Colors;
    base_16: Base16Colors;
}

export interface ThemeRegistry {
    [themeName: string]: Base46Theme;
}

/**
 * Theme info for display in UI
 */
export interface ThemeInfo {
    name: string;
    displayName: string;
    type: 'dark' | 'light';
    previewColors: string[]; // 4-6 colors for preview swatches
}

/**
 * CSS variables that can be overridden by base46 themes
 */
export const CSS_VARIABLE_KEYS = [
    '--background',
    '--foreground',
    '--card',
    '--card-foreground',
    '--popover',
    '--popover-foreground',
    '--primary',
    '--primary-foreground',
    '--secondary',
    '--secondary-foreground',
    '--muted',
    '--muted-foreground',
    '--accent',
    '--accent-foreground',
    '--destructive',
    '--destructive-foreground',
    '--border',
    '--input',
    '--ring',
    '--chart-1',
    '--chart-2',
    '--chart-3',
    '--chart-4',
    '--chart-5',
    '--sidebar',
    '--sidebar-foreground',
    '--sidebar-primary',
    '--sidebar-primary-foreground',
    '--sidebar-accent',
    '--sidebar-accent-foreground',
    '--sidebar-border',
    '--sidebar-ring',
    '--chat-user-bg',
    '--chat-user-foreground',
] as const;

export type CSSVariableKey = (typeof CSS_VARIABLE_KEYS)[number];
