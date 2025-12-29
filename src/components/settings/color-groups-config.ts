// Color group configuration for theme editor

export interface ColorItem {
    key: string;
    label: string;
    description?: string;
}

export interface ColorGroupConfig {
    title: string;
    titleKey: string;
    description: string;
    colors: ColorItem[];
}

// Base30 color groups configuration
export const BASE30_GROUPS: ColorGroupConfig[] = [
    {
        title: 'Background Colors',
        titleKey: 'themeEditor.groups.backgrounds',
        description: 'Main UI background colors',
        colors: [
            { key: 'white', label: 'white', description: 'Light text color (dark in light themes)' },
            { key: 'darker_black', label: 'darker_black', description: 'Darkest background' },
            { key: 'black', label: 'black', description: 'Main background' },
            { key: 'black2', label: 'black2', description: 'Secondary background' },
            { key: 'one_bg', label: 'one_bg', description: 'Primary background' },
            { key: 'one_bg2', label: 'one_bg2', description: 'Secondary container' },
            { key: 'one_bg3', label: 'one_bg3', description: 'Tertiary container' },
            { key: 'statusline_bg', label: 'statusline_bg', description: 'Status bar background' },
            { key: 'lightbg', label: 'lightbg', description: 'Light background accent' },
        ],
    },
    {
        title: 'Gray & Text Colors',
        titleKey: 'themeEditor.groups.grays',
        description: 'Text and border colors',
        colors: [
            { key: 'grey', label: 'grey', description: 'Primary gray' },
            { key: 'grey_fg', label: 'grey_fg', description: 'Gray foreground' },
            { key: 'grey_fg2', label: 'grey_fg2', description: 'Secondary gray foreground' },
            { key: 'light_grey', label: 'light_grey', description: 'Light gray' },
            { key: 'line', label: 'line', description: 'Border/line color' },
        ],
    },
    {
        title: 'Primary Colors',
        titleKey: 'themeEditor.groups.primary',
        description: 'Main accent and theme colors',
        colors: [
            { key: 'red', label: 'red', description: 'Error/destructive' },
            { key: 'baby_pink', label: 'baby_pink', description: 'Light pink accent' },
            { key: 'pink', label: 'pink', description: 'Pink accent' },
            { key: 'green', label: 'green', description: 'Success color' },
            { key: 'vibrant_green', label: 'vibrant_green', description: 'Bright green' },
            { key: 'blue', label: 'blue', description: 'Primary accent' },
            { key: 'nord_blue', label: 'nord_blue', description: 'Nord-style blue' },
            { key: 'cyan', label: 'cyan', description: 'Cyan accent' },
            { key: 'teal', label: 'teal', description: 'Teal accent' },
            { key: 'yellow', label: 'yellow', description: 'Warning color' },
            { key: 'sun', label: 'sun', description: 'Sun/golden color' },
            { key: 'orange', label: 'orange', description: 'Orange accent' },
            { key: 'purple', label: 'purple', description: 'Purple accent' },
            { key: 'dark_purple', label: 'dark_purple', description: 'Dark purple' },
        ],
    },
    {
        title: 'UI Element Colors',
        titleKey: 'themeEditor.groups.ui',
        description: 'Specific UI component colors',
        colors: [
            { key: 'pmenu_bg', label: 'pmenu_bg', description: 'Popup menu background' },
            { key: 'folder_bg', label: 'folder_bg', description: 'Folder icon background' },
        ],
    },
];

// Base16 color groups configuration
export const BASE16_GROUPS: ColorGroupConfig[] = [
    {
        title: 'Background Shades',
        titleKey: 'themeEditor.groups.base16Backgrounds',
        description: 'Background and selection colors (base00-base03)',
        colors: [
            { key: 'base00', label: 'base00', description: 'Default background' },
            { key: 'base01', label: 'base01', description: 'Lighter background' },
            { key: 'base02', label: 'base02', description: 'Selection background' },
            { key: 'base03', label: 'base03', description: 'Comments, invisibles' },
        ],
    },
    {
        title: 'Foreground Shades',
        titleKey: 'themeEditor.groups.base16Foregrounds',
        description: 'Text and foreground colors (base04-base07)',
        colors: [
            { key: 'base04', label: 'base04', description: 'Dark foreground' },
            { key: 'base05', label: 'base05', description: 'Default foreground' },
            { key: 'base06', label: 'base06', description: 'Light foreground' },
            { key: 'base07', label: 'base07', description: 'Light background' },
        ],
    },
    {
        title: 'Syntax Colors',
        titleKey: 'themeEditor.groups.base16Syntax',
        description: 'Syntax highlighting colors (base08-base0F)',
        colors: [
            { key: 'base08', label: 'base08', description: 'Variables, tags' },
            { key: 'base09', label: 'base09', description: 'Integers, constants' },
            { key: 'base0A', label: 'base0A', description: 'Classes, bold' },
            { key: 'base0B', label: 'base0B', description: 'Strings, code' },
            { key: 'base0C', label: 'base0C', description: 'Regex, escape chars' },
            { key: 'base0D', label: 'base0D', description: 'Functions, headings' },
            { key: 'base0E', label: 'base0E', description: 'Keywords, storage' },
            { key: 'base0F', label: 'base0F', description: 'Deprecated' },
        ],
    },
];
