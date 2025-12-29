/**
 * Color utilities and Base46 theme generator
 * Generates a complete Base46 theme from just 4 user-selected colors
 */

// Convert hex to RGB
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

// Convert RGB to hex
function rgbToHex(r: number, g: number, b: number): string {
    const toHex = (n: number) => {
        const hex = Math.round(Math.max(0, Math.min(255, n))).toString(16);
        return hex.length === 1 ? '0' + hex : hex;
    };
    return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
}

// Convert RGB to HSL
function rgbToHsl(r: number, g: number, b: number): { h: number; s: number; l: number } {
    r /= 255;
    g /= 255;
    b /= 255;

    const max = Math.max(r, g, b);
    const min = Math.min(r, g, b);
    let h = 0;
    let s = 0;
    const l = (max + min) / 2;

    if (max !== min) {
        const d = max - min;
        s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
        switch (max) {
            case r:
                h = ((g - b) / d + (g < b ? 6 : 0)) / 6;
                break;
            case g:
                h = ((b - r) / d + 2) / 6;
                break;
            case b:
                h = ((r - g) / d + 4) / 6;
                break;
        }
    }

    return { h: h * 360, s: s * 100, l: l * 100 };
}

// Convert HSL to RGB
function hslToRgb(h: number, s: number, l: number): { r: number; g: number; b: number } {
    h /= 360;
    s /= 100;
    l /= 100;

    let r, g, b;

    if (s === 0) {
        r = g = b = l;
    } else {
        const hue2rgb = (p: number, q: number, t: number) => {
            if (t < 0) t += 1;
            if (t > 1) t -= 1;
            if (t < 1 / 6) return p + (q - p) * 6 * t;
            if (t < 1 / 2) return q;
            if (t < 2 / 3) return p + (q - p) * (2 / 3 - t) * 6;
            return p;
        };

        const q = l < 0.5 ? l * (1 + s) : l + s - l * s;
        const p = 2 * l - q;
        r = hue2rgb(p, q, h + 1 / 3);
        g = hue2rgb(p, q, h);
        b = hue2rgb(p, q, h - 1 / 3);
    }

    return { r: r * 255, g: g * 255, b: b * 255 };
}

// Lighten a color by a percentage
export function lighten(hex: string, percent: number): string {
    const rgb = hexToRgb(hex);
    const hsl = rgbToHsl(rgb.r, rgb.g, rgb.b);
    hsl.l = Math.min(100, hsl.l + percent);
    const result = hslToRgb(hsl.h, hsl.s, hsl.l);
    return rgbToHex(result.r, result.g, result.b);
}

// Darken a color by a percentage
export function darken(hex: string, percent: number): string {
    const rgb = hexToRgb(hex);
    const hsl = rgbToHsl(rgb.r, rgb.g, rgb.b);
    hsl.l = Math.max(0, hsl.l - percent);
    const result = hslToRgb(hsl.h, hsl.s, hsl.l);
    return rgbToHex(result.r, result.g, result.b);
}

// Adjust saturation
export function saturate(hex: string, percent: number): string {
    const rgb = hexToRgb(hex);
    const hsl = rgbToHsl(rgb.r, rgb.g, rgb.b);
    hsl.s = Math.min(100, Math.max(0, hsl.s + percent));
    const result = hslToRgb(hsl.h, hsl.s, hsl.l);
    return rgbToHex(result.r, result.g, result.b);
}

// Mix two colors
export function mix(hex1: string, hex2: string, weight: number = 50): string {
    const rgb1 = hexToRgb(hex1);
    const rgb2 = hexToRgb(hex2);
    const w = weight / 100;

    const r = rgb1.r * w + rgb2.r * (1 - w);
    const g = rgb1.g * w + rgb2.g * (1 - w);
    const b = rgb1.b * w + rgb2.b * (1 - w);

    return rgbToHex(r, g, b);
}

// Shift hue by degrees
export function shiftHue(hex: string, degrees: number): string {
    const rgb = hexToRgb(hex);
    const hsl = rgbToHsl(rgb.r, rgb.g, rgb.b);
    hsl.h = (hsl.h + degrees + 360) % 360;
    const result = hslToRgb(hsl.h, hsl.s, hsl.l);
    return rgbToHex(result.r, result.g, result.b);
}

// Get luminance to determine if color is light or dark
export function getLuminance(hex: string): number {
    const rgb = hexToRgb(hex);
    const [r, g, b] = [rgb.r, rgb.g, rgb.b].map(v => {
        v /= 255;
        return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function isLightColor(hex: string): boolean {
    return getLuminance(hex) > 0.5;
}

/**
 * Simple mode input colors
 */
export interface SimpleThemeColors {
    background: string; // Main background color
    foreground: string; // Main text color
    accent: string; // Primary accent (buttons, links)
    secondary: string; // Secondary accent (success, info)
}

/**
 * Generate a complete Base46 theme from 4 simple colors
 */
export function generateBase46FromSimple(
    colors: SimpleThemeColors,
    themeType: 'dark' | 'light'
): {
    base_30: Record<string, string>;
    base_16: Record<string, string>;
} {
    const { background, foreground, accent, secondary } = colors;
    const isDark = themeType === 'dark';

    // Generate background variants
    const darker_black = isDark ? darken(background, 3) : lighten(background, 3);
    const black = background;
    const black2 = isDark ? lighten(background, 3) : darken(background, 3);
    const one_bg = isDark ? lighten(background, 5) : darken(background, 5);
    const one_bg2 = isDark ? lighten(background, 10) : darken(background, 10);
    const one_bg3 = isDark ? lighten(background, 12) : darken(background, 12);
    const statusline_bg = isDark ? lighten(background, 2) : darken(background, 2);
    const lightbg = isDark ? lighten(background, 8) : darken(background, 8);
    const line = isDark ? lighten(background, 7) : darken(background, 7);

    // Generate grey variants from mix of bg and fg
    const grey = mix(background, foreground, 70);
    const grey_fg = mix(background, foreground, 55);
    const grey_fg2 = mix(background, foreground, 45);
    const light_grey = mix(background, foreground, 40);

    // Generate accent color variants
    const red = shiftHue(accent, -30);
    const pink = saturate(shiftHue(accent, -60), 20);
    const baby_pink = lighten(pink, 15);
    const orange = shiftHue(accent, 30);
    const yellow = shiftHue(secondary, 30);
    const sun = lighten(yellow, 10);
    const green = secondary;
    const vibrant_green = saturate(lighten(secondary, 10), 20);
    const blue = accent;
    const nord_blue = mix(accent, '#81A1C1', 50);
    const cyan = shiftHue(accent, 180);
    const teal = mix(cyan, secondary, 50);
    const purple = shiftHue(accent, -90);
    const dark_purple = darken(purple, 10);

    const base_30: Record<string, string> = {
        white: foreground,
        darker_black,
        black,
        black2,
        one_bg,
        one_bg2,
        one_bg3,
        grey,
        grey_fg,
        grey_fg2,
        light_grey,
        red,
        baby_pink,
        pink,
        line,
        green,
        vibrant_green,
        nord_blue,
        blue,
        yellow,
        sun,
        purple,
        dark_purple,
        teal,
        orange,
        cyan,
        statusline_bg,
        lightbg,
        pmenu_bg: accent,
        folder_bg: accent,
    };

    // Generate base16 colors for syntax highlighting
    const base_16: Record<string, string> = {
        base00: background,
        base01: one_bg,
        base02: one_bg2,
        base03: grey,
        base04: grey_fg,
        base05: foreground,
        base06: isDark ? lighten(foreground, 5) : darken(foreground, 5),
        base07: isDark ? lighten(foreground, 10) : darken(foreground, 10),
        base08: red, // Variables, tags
        base09: orange, // Integers, constants
        base0A: yellow, // Classes
        base0B: green, // Strings
        base0C: cyan, // Regex, escape chars
        base0D: blue, // Functions
        base0E: purple, // Keywords
        base0F: darken(red, 10), // Deprecated
    };

    return { base_30, base_16 };
}

/**
 * Preset simple color schemes for quick selection
 */
export const SIMPLE_PRESETS = {
    ocean: {
        name: 'Ocean',
        dark: {
            background: '#1a1b26',
            foreground: '#c0caf5',
            accent: '#7aa2f7',
            secondary: '#9ece6a',
        },
        light: {
            background: '#f5f5f5',
            foreground: '#343b58',
            accent: '#2e7de9',
            secondary: '#587539',
        },
    },
    forest: {
        name: 'Forest',
        dark: {
            background: '#1e2326',
            foreground: '#d3c6aa',
            accent: '#a7c080',
            secondary: '#83c092',
        },
        light: {
            background: '#fdf6e3',
            foreground: '#5c6a72',
            accent: '#8da101',
            secondary: '#35a77c',
        },
    },
    sunset: {
        name: 'Sunset',
        dark: {
            background: '#1f1d2e',
            foreground: '#e0def4',
            accent: '#eb6f92',
            secondary: '#f6c177',
        },
        light: {
            background: '#faf4ed',
            foreground: '#575279',
            accent: '#b4637a',
            secondary: '#ea9d34',
        },
    },
    nord: {
        name: 'Nord',
        dark: {
            background: '#2e3440',
            foreground: '#eceff4',
            accent: '#88c0d0',
            secondary: '#a3be8c',
        },
        light: {
            background: '#eceff4',
            foreground: '#2e3440',
            accent: '#5e81ac',
            secondary: '#a3be8c',
        },
    },
    monokai: {
        name: 'Monokai',
        dark: {
            background: '#272822',
            foreground: '#f8f8f2',
            accent: '#66d9ef',
            secondary: '#a6e22e',
        },
        light: {
            background: '#fafafa',
            foreground: '#272822',
            accent: '#0095d8',
            secondary: '#7eb105',
        },
    },
};
