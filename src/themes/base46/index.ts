/**
 * base46 Theme Registry
 *
 * Provides access to all bundled base46 themes.
 */

import type { Base46Theme, ThemeInfo, ThemeRegistry } from './types';
import themesData from './themes.json';
import { getThemePreviewColors } from './mapping';

// Cast imported JSON to proper type
const themes = themesData as ThemeRegistry;

/**
 * List of all available themes with metadata
 */
export const THEME_LIST: ThemeInfo[] = [
    { name: 'aquarium', displayName: 'Aquarium', type: 'dark', previewColors: [] },
    { name: 'ashes', displayName: 'Ashes', type: 'dark', previewColors: [] },
    { name: 'ayu_dark', displayName: 'Ayu Dark', type: 'dark', previewColors: [] },
    { name: 'ayu_light', displayName: 'Ayu Light', type: 'light', previewColors: [] },
    { name: 'bearded-arc', displayName: 'Bearded Arc', type: 'dark', previewColors: [] },
    { name: 'blossom_light', displayName: 'Blossom Light', type: 'light', previewColors: [] },
    { name: 'catppuccin', displayName: 'Catppuccin', type: 'dark', previewColors: [] },
    { name: 'chadracula-evondev', displayName: 'Chadracula Evondev', type: 'dark', previewColors: [] },
    { name: 'chadracula', displayName: 'Chadracula', type: 'dark', previewColors: [] },
    { name: 'chadtain', displayName: 'Chadtain', type: 'dark', previewColors: [] },
    { name: 'chocolate', displayName: 'Chocolate', type: 'dark', previewColors: [] },
    { name: 'dark_horizon', displayName: 'Dark Horizon', type: 'dark', previewColors: [] },
    { name: 'decay', displayName: 'Decay', type: 'dark', previewColors: [] },
    { name: 'doomchad', displayName: 'Doom Chad', type: 'dark', previewColors: [] },
    { name: 'everblush', displayName: 'Everblush', type: 'dark', previewColors: [] },
    { name: 'everforest', displayName: 'Everforest', type: 'dark', previewColors: [] },
    { name: 'everforest_light', displayName: 'Everforest Light', type: 'light', previewColors: [] },
    { name: 'falcon', displayName: 'Falcon', type: 'dark', previewColors: [] },
    { name: 'flex-light', displayName: 'Flex Light', type: 'light', previewColors: [] },
    { name: 'flexoki-light', displayName: 'Flexoki Light', type: 'light', previewColors: [] },
    { name: 'flexoki', displayName: 'Flexoki', type: 'dark', previewColors: [] },
    { name: 'gatekeeper', displayName: 'Gatekeeper', type: 'dark', previewColors: [] },
    { name: 'github_dark', displayName: 'GitHub Dark', type: 'dark', previewColors: [] },
    { name: 'github_light', displayName: 'GitHub Light', type: 'light', previewColors: [] },
    { name: 'gruvbox', displayName: 'Gruvbox', type: 'dark', previewColors: [] },
    { name: 'gruvbox_light', displayName: 'Gruvbox Light', type: 'light', previewColors: [] },
    { name: 'gruvchad', displayName: 'Gruvchad', type: 'dark', previewColors: [] },
    { name: 'jabuti', displayName: 'Jabuti', type: 'dark', previewColors: [] },
    { name: 'jellybeans', displayName: 'Jellybeans', type: 'dark', previewColors: [] },
    { name: 'kanagawa', displayName: 'Kanagawa', type: 'dark', previewColors: [] },
    { name: 'material-darker', displayName: 'Material Darker', type: 'dark', previewColors: [] },
    { name: 'material-lighter', displayName: 'Material Lighter', type: 'light', previewColors: [] },
    { name: 'melange', displayName: 'Melange', type: 'dark', previewColors: [] },
    { name: 'mito-laser', displayName: 'Mito Laser', type: 'dark', previewColors: [] },
    { name: 'monekai', displayName: 'Monekai', type: 'dark', previewColors: [] },
    { name: 'monochrome', displayName: 'Monochrome', type: 'dark', previewColors: [] },
    { name: 'mountain', displayName: 'Mountain', type: 'dark', previewColors: [] },
    { name: 'nano-light', displayName: 'Nano Light', type: 'light', previewColors: [] },
    { name: 'nightfox', displayName: 'Nightfox', type: 'dark', previewColors: [] },
    { name: 'nightlamp', displayName: 'Nightlamp', type: 'dark', previewColors: [] },
    { name: 'nightowl', displayName: 'Night Owl', type: 'dark', previewColors: [] },
    { name: 'nord', displayName: 'Nord', type: 'dark', previewColors: [] },
    { name: 'oceanic-light', displayName: 'Oceanic Light', type: 'light', previewColors: [] },
    { name: 'oceanic-next', displayName: 'Oceanic Next', type: 'dark', previewColors: [] },
    { name: 'one_light', displayName: 'One Light', type: 'light', previewColors: [] },
    { name: 'onedark', displayName: 'One Dark', type: 'dark', previewColors: [] },
    { name: 'onenord', displayName: 'One Nord', type: 'dark', previewColors: [] },
    { name: 'onenord_light', displayName: 'One Nord Light', type: 'light', previewColors: [] },
    { name: 'oxocarbon', displayName: 'Oxocarbon', type: 'dark', previewColors: [] },
    { name: 'palenight', displayName: 'Palenight', type: 'dark', previewColors: [] },
    { name: 'paper', displayName: 'Paper', type: 'light', previewColors: [] },
    { name: 'pastelDark', displayName: 'Pastel Dark', type: 'dark', previewColors: [] },
    { name: 'pastelbeans', displayName: 'Pastel Beans', type: 'dark', previewColors: [] },
    { name: 'penumbra_dark', displayName: 'Penumbra Dark', type: 'dark', previewColors: [] },
    { name: 'penumbra_light', displayName: 'Penumbra Light', type: 'light', previewColors: [] },
    { name: 'poimandres', displayName: 'Poimandres', type: 'dark', previewColors: [] },
    { name: 'radium', displayName: 'Radium', type: 'dark', previewColors: [] },
    { name: 'rosepine-dawn', displayName: 'Rose Pine Dawn', type: 'light', previewColors: [] },
    { name: 'rosepine', displayName: 'Rose Pine', type: 'dark', previewColors: [] },
    { name: 'rxyhn', displayName: 'Rxyhn', type: 'dark', previewColors: [] },
    { name: 'solarized_dark', displayName: 'Solarized Dark', type: 'dark', previewColors: [] },
    { name: 'solarized_osaka', displayName: 'Solarized Osaka', type: 'dark', previewColors: [] },
    { name: 'sweetpastel', displayName: 'Sweet Pastel', type: 'dark', previewColors: [] },
    { name: 'tokyodark', displayName: 'Tokyo Dark', type: 'dark', previewColors: [] },
    { name: 'tokyonight', displayName: 'Tokyo Night', type: 'dark', previewColors: [] },
    { name: 'tomorrow_night', displayName: 'Tomorrow Night', type: 'dark', previewColors: [] },
    { name: 'tundra', displayName: 'Tundra', type: 'dark', previewColors: [] },
    { name: 'vscode_dark', displayName: 'VS Code Dark', type: 'dark', previewColors: [] },
    { name: 'win98', displayName: 'Windows 98', type: 'light', previewColors: [] },
    { name: 'winxp', displayName: 'Windows XP', type: 'light', previewColors: [] },
    { name: 'longhorn', displayName: 'Windows Longhorn', type: 'light', previewColors: [] },
    { name: 'longhorn-dark', displayName: 'Windows Longhorn Dark', type: 'dark', previewColors: [] },
    { name: 'wombat', displayName: 'Wombat', type: 'dark', previewColors: [] },
    { name: 'yoru', displayName: 'Yoru', type: 'dark', previewColors: [] },
];

// Initialize preview colors for each theme
THEME_LIST.forEach(info => {
    const theme = themes[info.name];
    if (theme) {
        info.previewColors = getThemePreviewColors(theme);
    }
});

/**
 * Get all dark themes
 */
export function getDarkThemes(): ThemeInfo[] {
    return THEME_LIST.filter(t => t.type === 'dark');
}

/**
 * Get all light themes
 */
export function getLightThemes(): ThemeInfo[] {
    return THEME_LIST.filter(t => t.type === 'light');
}

/**
 * Get a theme by name
 */
export function getTheme(name: string): Base46Theme | null {
    return themes[name] || null;
}

/**
 * Get theme info by name
 */
export function getThemeInfo(name: string): ThemeInfo | null {
    return THEME_LIST.find(t => t.name === name) || null;
}

/**
 * Check if a theme exists
 */
export function hasTheme(name: string): boolean {
    return name in themes;
}

/**
 * Get all theme names
 */
export function getAllThemeNames(): string[] {
    return Object.keys(themes);
}

// Re-export types and utilities
export * from './types';
export * from './mapping';
export * from './parser';
export * from './shiki-theme';
