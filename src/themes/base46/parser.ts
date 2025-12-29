/**
 * Lua Theme Parser
 *
 * Parses NvChad base46 theme files (Lua format) into JSON.
 * Uses regex-based parsing since Lua theme files have a predictable structure.
 */

import type { Base30Colors, Base16Colors, Base46Theme } from './types';

/**
 * Parse a Lua table string into a JavaScript object
 * Handles the format: { key = "value", key2 = "value2" }
 */
function parseLuaTable(tableStr: string): Record<string, string> {
    const result: Record<string, string> = {};

    // Match patterns like: key = "value" or key = "#hexcolor"
    const pattern = /(\w+)\s*=\s*["']([^"']+)["']/g;
    let match;

    while ((match = pattern.exec(tableStr)) !== null) {
        const [, key, value] = match;
        result[key] = value;
    }

    return result;
}

/**
 * Extract a named table from Lua content
 * Matches patterns like: M.base_30 = { ... }
 */
function extractLuaTable(content: string, tableName: string): string | null {
    // Handle both M.table_name = { and local table_name = {
    const patterns = [new RegExp(`M\\.${tableName}\\s*=\\s*\\{([^}]+)\\}`, 's'), new RegExp(`${tableName}\\s*=\\s*\\{([^}]+)\\}`, 's')];

    for (const pattern of patterns) {
        const match = content.match(pattern);
        if (match) {
            return match[1];
        }
    }

    return null;
}

/**
 * Extract theme type (dark/light) from Lua content
 */
function extractThemeType(content: string): 'dark' | 'light' {
    // Match patterns like: M.type = "dark" or type = "light"
    const pattern = /(?:M\.)?type\s*=\s*["'](\w+)["']/;
    const match = content.match(pattern);

    if (match && match[1] === 'light') {
        return 'light';
    }

    return 'dark'; // Default to dark if not specified
}

/**
 * Parse a base46 Lua theme file content into a Base46Theme object
 */
export function parseLuaTheme(content: string, themeName: string): Base46Theme | null {
    try {
        // Extract base_30 table
        const base30Str = extractLuaTable(content, 'base_30');
        if (!base30Str) {
            console.warn(`Could not find base_30 table in theme: ${themeName}`);
            return null;
        }

        // Extract base_16 table
        const base16Str = extractLuaTable(content, 'base_16');
        if (!base16Str) {
            console.warn(`Could not find base_16 table in theme: ${themeName}`);
            return null;
        }

        // Parse tables
        const base30 = parseLuaTable(base30Str) as unknown as Base30Colors;
        const base16 = parseLuaTable(base16Str) as unknown as Base16Colors;

        // Extract type
        const type = extractThemeType(content);

        return {
            name: themeName,
            type,
            base_30: base30,
            base_16: base16,
        };
    } catch (error) {
        console.error(`Failed to parse theme ${themeName}:`, error);
        return null;
    }
}

/**
 * Validate that a parsed theme has all required colors
 */
export function validateTheme(theme: Base46Theme): boolean {
    const requiredBase30Keys: (keyof Base30Colors)[] = [
        'white',
        'black',
        'one_bg',
        'one_bg2',
        'one_bg3',
        'grey',
        'grey_fg',
        'red',
        'green',
        'blue',
        'yellow',
        'purple',
        'line',
    ];

    const requiredBase16Keys: (keyof Base16Colors)[] = ['base00', 'base01', 'base02', 'base03', 'base04', 'base05'];

    for (const key of requiredBase30Keys) {
        if (!theme.base_30[key]) {
            console.warn(`Theme ${theme.name} missing base_30.${key}`);
            return false;
        }
    }

    for (const key of requiredBase16Keys) {
        if (!theme.base_16[key]) {
            console.warn(`Theme ${theme.name} missing base_16.${key}`);
            return false;
        }
    }

    return true;
}
