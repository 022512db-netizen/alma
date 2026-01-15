/**
 * Generate Shiki themes from base46 base_16 colors
 *
 * Maps Base16 color scheme to TextMate/VS Code theme format used by Shiki.
 * Base16 color roles:
 * - base00: Default Background
 * - base01: Lighter Background (unused)
 * - base02: Selection Background
 * - base03: Comments, Invisibles
 * - base04: Dark Foreground (unused)
 * - base05: Default Foreground
 * - base06: Light Foreground (unused)
 * - base07: Light Background (unused)
 * - base08: Variables, XML Tags, Markup Link Text, Markup Lists, Diff Deleted
 * - base09: Integers, Boolean, Constants, XML Attributes, Markup Link Url
 * - base0A: Classes, Markup Bold, Search Text Background
 * - base0B: Strings, Inherited Class, Markup Code, Diff Inserted
 * - base0C: Support, Regular Expressions, Escape Characters, Markup Quotes
 * - base0D: Functions, Methods, Attribute IDs, Headings
 * - base0E: Keywords, Storage, Selector, Markup Italic, Diff Changed
 * - base0F: Deprecated, Opening/Closing Embedded Language Tags
 */

import type { ThemeRegistration } from 'shiki';
import type { Base16Colors, Base46Theme } from './types';

/**
 * Parse hex color to RGB values
 */
function hexToRgb(hex: string): { r: number; g: number; b: number } {
    const result = /^#?([a-f\d]{2})([a-f\d]{2})([a-f\d]{2})$/i.exec(hex);
    if (!result) {
        return { r: 0, g: 0, b: 0 };
    }
    return {
        r: parseInt(result[1], 16),
        g: parseInt(result[2], 16),
        b: parseInt(result[3], 16),
    };
}

/**
 * Convert RGB to hex color
 */
function rgbToHex(r: number, g: number, b: number): string {
    return '#' + [r, g, b].map(x => Math.round(x).toString(16).padStart(2, '0')).join('');
}

/**
 * Calculate relative luminance of a color (WCAG formula)
 */
function getLuminance(hex: string): number {
    const { r, g, b } = hexToRgb(hex);
    const [rs, gs, bs] = [r, g, b].map(c => {
        c = c / 255;
        return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * rs + 0.7152 * gs + 0.0722 * bs;
}

/**
 * Calculate contrast ratio between two colors (WCAG formula)
 */
function getContrastRatio(fg: string, bg: string): number {
    const l1 = getLuminance(fg);
    const l2 = getLuminance(bg);
    const lighter = Math.max(l1, l2);
    const darker = Math.min(l1, l2);
    return (lighter + 0.05) / (darker + 0.05);
}

/**
 * Lighten a color by a given factor
 */
function lightenColor(hex: string, factor: number): string {
    const { r, g, b } = hexToRgb(hex);
    return rgbToHex(r + (255 - r) * factor, g + (255 - g) * factor, b + (255 - b) * factor);
}

/**
 * Ensure comment color has sufficient contrast with background
 * Minimum contrast ratio of 3.5:1 for readability
 */
function ensureCommentContrast(commentColor: string, backgroundColor: string, isDark: boolean): string {
    const MIN_CONTRAST_RATIO = 3.5;
    let color = commentColor;
    let iterations = 0;
    const maxIterations = 20;

    while (getContrastRatio(color, backgroundColor) < MIN_CONTRAST_RATIO && iterations < maxIterations) {
        // For dark themes, lighten the comment color; for light themes, darken it
        color = isDark ? lightenColor(color, 0.15) : darkenColor(color, 0.15);
        iterations++;
    }

    return color;
}

/**
 * Darken a color by a given factor
 */
function darkenColor(hex: string, factor: number): string {
    const { r, g, b } = hexToRgb(hex);
    return rgbToHex(r * (1 - factor), g * (1 - factor), b * (1 - factor));
}

/**
 * Default base16 colors (One Dark Pro inspired) used when theme doesn't have base_16
 */
const DEFAULT_DARK_BASE16: Required<Base16Colors> = {
    base00: '#282c34',
    base01: '#353b45',
    base02: '#3e4451',
    base03: '#7f848e', // Increased brightness for better contrast with dark backgrounds
    base04: '#565c64',
    base05: '#abb2bf',
    base06: '#b6bdca',
    base07: '#c8ccd4',
    base08: '#e06c75',
    base09: '#d19a66',
    base0A: '#e5c07b',
    base0B: '#98c379',
    base0C: '#56b6c2',
    base0D: '#61afef',
    base0E: '#c678dd',
    base0F: '#be5046',
};

const DEFAULT_LIGHT_BASE16: Required<Base16Colors> = {
    base00: '#fafafa',
    base01: '#f0f0f1',
    base02: '#e5e5e6',
    base03: '#a0a1a7',
    base04: '#696c77',
    base05: '#383a42',
    base06: '#202227',
    base07: '#090a0b',
    base08: '#e45649',
    base09: '#986801',
    base0A: '#c18401',
    base0B: '#50a14f',
    base0C: '#0184bc',
    base0D: '#4078f2',
    base0E: '#a626a4',
    base0F: '#ca1243',
};

/**
 * Get complete base16 colors with fallbacks and contrast adjustments
 */
function getCompleteBase16(theme: Base46Theme): Required<Base16Colors> {
    const defaults = theme.type === 'dark' ? DEFAULT_DARK_BASE16 : DEFAULT_LIGHT_BASE16;
    const { base_16 } = theme;
    const isDark = theme.type === 'dark';

    // Get the background color first
    const base00 = base_16.base00 ?? defaults.base00;

    // Get the raw comment color
    const rawBase03 = base_16.base03 ?? defaults.base03;

    // Ensure comment color has sufficient contrast with background
    const base03 = ensureCommentContrast(rawBase03, base00, isDark);

    return {
        base00,
        base01: base_16.base01 ?? defaults.base01,
        base02: base_16.base02 ?? defaults.base02,
        base03,
        base04: base_16.base04 ?? defaults.base04,
        base05: base_16.base05 ?? defaults.base05,
        base06: base_16.base06 ?? defaults.base06,
        base07: base_16.base07 ?? defaults.base07,
        base08: base_16.base08 ?? defaults.base08,
        base09: base_16.base09 ?? defaults.base09,
        base0A: base_16.base0A ?? defaults.base0A,
        base0B: base_16.base0B ?? defaults.base0B,
        base0C: base_16.base0C ?? defaults.base0C,
        base0D: base_16.base0D ?? defaults.base0D,
        base0E: base_16.base0E ?? defaults.base0E,
        base0F: base_16.base0F ?? defaults.base0F,
    };
}

/**
 * Generate a Shiki-compatible theme from base46 theme
 */
export function generateShikiTheme(theme: Base46Theme): ThemeRegistration {
    const colors = getCompleteBase16(theme);
    const themeName = `base46-${theme.name}`;

    return {
        name: themeName,
        type: theme.type,
        colors: {
            'editor.background': colors.base00,
            'editor.foreground': colors.base05,
            'editor.selectionBackground': colors.base02,
            'editor.lineHighlightBackground': colors.base01,
            'editorCursor.foreground': colors.base05,
            'editorWhitespace.foreground': colors.base03,
        },
        tokenColors: [
            // Comments
            {
                scope: ['comment', 'punctuation.definition.comment'],
                settings: {
                    foreground: colors.base03,
                    fontStyle: 'italic',
                },
            },
            // Variables
            {
                scope: ['variable', 'variable.other', 'variable.parameter', 'meta.definition.variable', 'entity.name.variable'],
                settings: {
                    foreground: colors.base08,
                },
            },
            // Constants, numbers, booleans
            {
                scope: ['constant', 'constant.numeric', 'constant.language', 'constant.character', 'constant.other', 'support.constant'],
                settings: {
                    foreground: colors.base09,
                },
            },
            // Strings
            {
                scope: ['string', 'string.quoted', 'string.template'],
                settings: {
                    foreground: colors.base0B,
                },
            },
            // Escape characters, regex
            {
                scope: ['constant.character.escape', 'string.regexp', 'constant.other.character-class.regexp'],
                settings: {
                    foreground: colors.base0C,
                },
            },
            // Functions
            {
                scope: ['entity.name.function', 'meta.function-call', 'support.function', 'meta.function'],
                settings: {
                    foreground: colors.base0D,
                },
            },
            // Keywords
            {
                scope: ['keyword', 'keyword.control', 'keyword.operator.new', 'keyword.operator.expression', 'storage', 'storage.type', 'storage.modifier'],
                settings: {
                    foreground: colors.base0E,
                },
            },
            // Classes, types
            {
                scope: ['entity.name.class', 'entity.name.type', 'entity.other.inherited-class', 'support.class', 'support.type', 'entity.name.namespace'],
                settings: {
                    foreground: colors.base0A,
                },
            },
            // Tags (HTML, XML)
            {
                scope: ['entity.name.tag', 'meta.tag', 'punctuation.definition.tag'],
                settings: {
                    foreground: colors.base08,
                },
            },
            // Attributes
            {
                scope: ['entity.other.attribute-name'],
                settings: {
                    foreground: colors.base09,
                },
            },
            // Operators
            {
                scope: ['keyword.operator', 'punctuation.accessor'],
                settings: {
                    foreground: colors.base05,
                },
            },
            // Punctuation
            {
                scope: ['punctuation', 'punctuation.separator', 'punctuation.terminator', 'meta.brace'],
                settings: {
                    foreground: colors.base05,
                },
            },
            // Properties
            {
                scope: ['variable.other.property', 'variable.other.object.property', 'support.variable.property', 'meta.object-literal.key'],
                settings: {
                    foreground: colors.base08,
                },
            },
            // JSON keys
            {
                scope: ['support.type.property-name.json'],
                settings: {
                    foreground: colors.base0D,
                },
            },
            // Markdown headings
            {
                scope: ['markup.heading', 'entity.name.section'],
                settings: {
                    foreground: colors.base0D,
                    fontStyle: 'bold',
                },
            },
            // Markdown bold
            {
                scope: ['markup.bold'],
                settings: {
                    foreground: colors.base0A,
                    fontStyle: 'bold',
                },
            },
            // Markdown italic
            {
                scope: ['markup.italic'],
                settings: {
                    foreground: colors.base0E,
                    fontStyle: 'italic',
                },
            },
            // Markdown code
            {
                scope: ['markup.inline.raw', 'markup.raw'],
                settings: {
                    foreground: colors.base0B,
                },
            },
            // Markdown links
            {
                scope: ['markup.underline.link'],
                settings: {
                    foreground: colors.base0C,
                },
            },
            // Diff inserted
            {
                scope: ['markup.inserted', 'meta.diff.header.to-file'],
                settings: {
                    foreground: colors.base0B,
                },
            },
            // Diff deleted
            {
                scope: ['markup.deleted', 'meta.diff.header.from-file'],
                settings: {
                    foreground: colors.base08,
                },
            },
            // Diff changed
            {
                scope: ['markup.changed'],
                settings: {
                    foreground: colors.base0E,
                },
            },
            // Invalid/deprecated
            {
                scope: ['invalid', 'invalid.deprecated'],
                settings: {
                    foreground: colors.base0F,
                },
            },
        ],
    };
}

/**
 * CSS variables for syntax highlighting
 * These can be used as fallback when Shiki is not available
 */
export function getSyntaxCSSVariables(theme: Base46Theme): Record<string, string> {
    const colors = getCompleteBase16(theme);

    return {
        '--syntax-bg': colors.base00,
        '--syntax-fg': colors.base05,
        '--syntax-comment': colors.base03,
        '--syntax-variable': colors.base08,
        '--syntax-constant': colors.base09,
        '--syntax-string': colors.base0B,
        '--syntax-regex': colors.base0C,
        '--syntax-function': colors.base0D,
        '--syntax-keyword': colors.base0E,
        '--syntax-class': colors.base0A,
        '--syntax-tag': colors.base08,
        '--syntax-attribute': colors.base09,
        '--syntax-selection': colors.base02,
    };
}
