/**
 * RTK Bridge — transparently prefix Bash commands with the bundled `rtk` CLI
 * so that tool output is compressed at execution time by RTK itself, rather
 * than by a bespoke TypeScript re-implementation.
 *
 * The bridge:
 *   1. Resolves the platform-specific RTK binary (vendor/ in dev, Resources/ in packaged app).
 *   2. Detects whether a command is a simple, single invocation of an RTK-supported tool.
 *   3. Returns the prefixed command string (e.g. "git status" → "/path/to/rtk git status").
 *
 * Compound commands (pipes, chains, subshells) are left untouched — RTK only
 * makes sense when it can wrap the entire command.
 */

import { existsSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

// ---------------------------------------------------------------------------
// RTK database path for Alma-specific tracking
// ---------------------------------------------------------------------------

/**
 * Return the path where Alma stores its own RTK tracking database.
 * This keeps Alma's RTK stats separate from other RTK consumers (e.g. Claude Code).
 */
export function getRtkDbPath(): string {
    const platform = process.platform;
    let dataDir: string;
    if (platform === 'darwin') {
        dataDir = path.join(os.homedir(), 'Library', 'Application Support', 'alma');
    } else if (platform === 'win32') {
        dataDir = path.join(process.env.APPDATA || path.join(os.homedir(), 'AppData', 'Roaming'), 'alma');
    } else {
        dataDir = path.join(process.env.XDG_DATA_HOME || path.join(os.homedir(), '.local', 'share'), 'alma');
    }
    return path.join(dataDir, 'rtk-tracking.db');
}

// ---------------------------------------------------------------------------
// RTK binary resolution
// ---------------------------------------------------------------------------

let resolvedRtkPath: string | null | undefined; // undefined = not yet resolved

function getRtkBinaryDir(): string | null {
    if (resolvedRtkPath !== undefined) return resolvedRtkPath;

    const isWin = process.platform === 'win32';
    const binaryName = isWin ? 'rtk.exe' : 'rtk';

    // 1. Packaged app: resources/rtk/rtk
    const __dirname = path.dirname(fileURLToPath(import.meta.url));
    const resourceDir = path.resolve(__dirname, '..', '..', 'resources', 'rtk');
    if (existsSync(path.join(resourceDir, binaryName))) {
        resolvedRtkPath = resourceDir;
        return resolvedRtkPath;
    }

    // 2. Development mode: vendor/rtk/<platform>-<arch>/rtk
    const platform = process.platform; // darwin, linux, win32
    const arch = process.arch; // arm64, x64
    const vendorDir = path.resolve(__dirname, '..', '..', 'vendor', 'rtk', `${platform}-${arch}`);
    if (existsSync(path.join(vendorDir, binaryName))) {
        resolvedRtkPath = vendorDir;
        return resolvedRtkPath;
    }

    // 3. System-installed RTK (e.g. via brew/cargo)
    const systemDirs = isWin
        ? [path.join(os.homedir(), '.cargo', 'bin')]
        : [path.join(os.homedir(), '.local', 'bin'), path.join(os.homedir(), '.cargo', 'bin'), '/usr/local/bin', '/opt/homebrew/bin'];

    for (const dir of systemDirs) {
        if (existsSync(path.join(dir, binaryName))) {
            resolvedRtkPath = dir;
            return resolvedRtkPath;
        }
    }

    resolvedRtkPath = null;
    return null;
}

/**
 * Return the directory containing the RTK binary (for adding to PATH),
 * or null if RTK is not available.
 */
export function getRtkDir(): string | null {
    return getRtkBinaryDir();
}

// ---------------------------------------------------------------------------
// Command detection
// ---------------------------------------------------------------------------

/**
 * Top-level binaries that RTK can wrap.
 * The set is intentionally conservative — only commands where RTK is known
 * to produce strictly better (smaller) output for LLM consumption.
 */
const RTK_SUPPORTED_BINARIES = new Set([
    'git',
    'npm',
    'pnpm',
    'yarn',
    'bun',
    'cargo',
    'grep',
    'rg',
    'find',
    'fd',
    'ls',
    'tree',
    'cat',
    'tsc',
    'eslint',
    'vitest',
    'jest',
    'pytest',
    'curl',
    'wget',
    'docker',
    'pip',
]);

/** Characters that indicate a compound/chained command. */
const COMPOUND_CHARS = /[|&;`$(){}]/;

/**
 * Extract the leading binary name from a simple command string.
 * Returns null for compound commands that RTK cannot wrap.
 */
function extractLeadingBinary(command: string): string | null {
    const trimmed = command.trim();

    // Reject compound commands outright
    if (COMPOUND_CHARS.test(trimmed)) return null;

    // Handle env-variable prefixes like "FOO=bar git status"
    const tokens = trimmed.split(/\s+/);
    let idx = 0;
    while (idx < tokens.length && /^[A-Za-z_]\w*=/.test(tokens[idx])) {
        idx++;
    }

    const binary = tokens[idx];
    if (!binary) return null;

    // Strip path prefix (e.g. /usr/bin/git → git)
    return binary.replace(/^.*\//, '');
}

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------

/**
 * If the command is a simple invocation of an RTK-supported tool and the RTK
 * binary is available, return the command prefixed with `rtk`.
 * Otherwise return the command unchanged.
 */
export function maybeApplyRtk(command: string): string {
    const rtkDir = getRtkBinaryDir();
    if (!rtkDir) return command;

    const binary = extractLeadingBinary(command);
    if (!binary || !RTK_SUPPORTED_BINARIES.has(binary)) return command;

    const isWin = process.platform === 'win32';
    const rtkBinary = path.join(rtkDir, isWin ? 'rtk.exe' : 'rtk');

    // Prefix: "/path/to/rtk git status" instead of "git status"
    return `${rtkBinary} ${command.trim()}`;
}

/**
 * Check if a command was RTK-prefixed (used by toolResultCleaner to skip
 * redundant post-processing).
 */
export function isRtkPrefixed(command: string): boolean {
    const rtkDir = getRtkBinaryDir();
    if (!rtkDir) return false;
    return command.startsWith(path.join(rtkDir, ''));
}
