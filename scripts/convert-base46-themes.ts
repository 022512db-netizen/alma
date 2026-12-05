#!/usr/bin/env npx tsx
/**
 * Convert base46 Lua themes to JSON
 *
 * This script fetches all base46 themes from NvChad's GitHub repository
 * and converts them to a single JSON file for use in Alma.
 *
 * Usage: npx tsx scripts/convert-base46-themes.ts
 */

import * as fs from 'fs';
import * as path from 'path';
import { fileURLToPath } from 'url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

interface Base30Colors {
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

interface Base16Colors {
    base00: string;
    base01: string;
    base02: string;
    base03: string;
    base04: string;
    base05: string;
    base06: string;
    base07: string;
    base08: string;
    base09: string;
    base0A: string;
    base0B: string;
    base0C: string;
    base0D: string;
    base0E: string;
    base0F: string;
}

interface Base46Theme {
    name: string;
    type: 'dark' | 'light';
    base_30: Base30Colors;
    base_16: Base16Colors;
}

interface ThemeRegistry {
    [themeName: string]: Base46Theme;
}

// List of all base46 themes (from NvChad/base46 repository)
const THEME_NAMES = [
    'aquarium',
    'ashes',
    'ayu_dark',
    'ayu_light',
    'bearded-arc',
    'blossom_light',
    'catppuccin',
    'chadracula-evondev',
    'chadracula',
    'chadtain',
    'chocolate',
    'dark_horizon',
    'decay',
    'doomchad',
    'everblush',
    'everforest',
    'everforest_light',
    'falcon',
    'flex-light',
    'flexoki-light',
    'flexoki',
    'gatekeeper',
    'github_dark',
    'github_light',
    'gruvbox',
    'gruvbox_light',
    'gruvchad',
    'jabuti',
    'jellybeans',
    'kanagawa',
    'material-darker',
    'material-lighter',
    'melange',
    'mito-laser',
    'monekai',
    'monochrome',
    'mountain',
    'nano-light',
    'nightfox',
    'nightlamp',
    'nightowl',
    'nord',
    'oceanic-light',
    'oceanic-next',
    'one_light',
    'onedark',
    'onenord',
    'onenord_light',
    'oxocarbon',
    'palenight',
    'pastelDark',
    'pastelbeans',
    'penumbra_dark',
    'penumbra_light',
    'poimandres',
    'radium',
    'rosepine-dawn',
    'rosepine',
    'rxyhn',
    'solarized_dark',
    'solarized_osaka',
    'sweetpastel',
    'tokyodark',
    'tokyonight',
    'tomorrow_night',
    'tundra',
    'vscode_dark',
    'wombat',
    'yoru',
];

const BASE_URL = 'https://raw.githubusercontent.com/NvChad/base46/refs/heads/v2.5/lua/base46/themes';

/**
 * Parse a Lua table string into a JavaScript object
 */
function parseLuaTable(tableStr: string): Record<string, string> {
    const result: Record<string, string> = {};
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
 */
function extractLuaTable(content: string, tableName: string): string | null {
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
 * Extract theme type from Lua content
 */
function extractThemeType(content: string): 'dark' | 'light' {
    const pattern = /(?:M\.)?type\s*=\s*["'](\w+)["']/;
    const match = content.match(pattern);

    if (match && match[1] === 'light') {
        return 'light';
    }

    return 'dark';
}

/**
 * Fetch and parse a single theme
 */
async function fetchTheme(themeName: string): Promise<Base46Theme | null> {
    const url = `${BASE_URL}/${themeName}.lua`;

    try {
        const response = await fetch(url);
        if (!response.ok) {
            console.error(`Failed to fetch ${themeName}: ${response.status}`);
            return null;
        }

        const content = await response.text();

        const base30Str = extractLuaTable(content, 'base_30');
        const base16Str = extractLuaTable(content, 'base_16');

        if (!base30Str || !base16Str) {
            console.error(`Could not parse tables for ${themeName}`);
            return null;
        }

        const base30 = parseLuaTable(base30Str) as unknown as Base30Colors;
        const base16 = parseLuaTable(base16Str) as unknown as Base16Colors;
        const type = extractThemeType(content);

        return {
            name: themeName,
            type,
            base_30: base30,
            base_16: base16,
        };
    } catch (error) {
        console.error(`Error fetching ${themeName}:`, error);
        return null;
    }
}

/**
 * Main function to fetch all themes and generate JSON
 */
async function main() {
    console.log('Fetching base46 themes from NvChad repository...\n');

    const registry: ThemeRegistry = {};
    let successCount = 0;
    let failCount = 0;

    for (const themeName of THEME_NAMES) {
        process.stdout.write(`Fetching ${themeName}... `);

        const theme = await fetchTheme(themeName);

        if (theme) {
            registry[themeName] = theme;
            console.log(`OK (${theme.type})`);
            successCount++;
        } else {
            console.log('FAILED');
            failCount++;
        }

        // Small delay to avoid rate limiting
        await new Promise(resolve => setTimeout(resolve, 100));
    }

    console.log(`\nSuccess: ${successCount}, Failed: ${failCount}`);

    // Write to file
    const outputPath = path.join(__dirname, '../shared/themes/base46/themes.json');
    fs.writeFileSync(outputPath, JSON.stringify(registry, null, 2));
    console.log(`\nWritten to: ${outputPath}`);

    // Generate theme list for index.ts
    const themeList = Object.keys(registry)
        .map(name => {
            const theme = registry[name];
            return `  { name: '${name}', type: '${theme.type}' }`;
        })
        .join(',\n');

    console.log('\nTheme list for index.ts:');
    console.log(`export const THEME_LIST = [\n${themeList}\n];`);
}

main().catch(console.error);
