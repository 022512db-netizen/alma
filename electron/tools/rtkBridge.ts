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
import { getShellInfo } from '../shellDetector';
import { getWorkspaceHostId } from './utils';
import { shellQuote } from './runningCli';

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
    const platformPath = isWin ? path.win32 : path;
    const binaryName = isWin ? 'rtk.exe' : 'rtk';

    // 1. Packaged app: resources/rtk/rtk
    const resourceDir = process.resourcesPath ? platformPath.join(process.resourcesPath, 'rtk') : null;
    if (resourceDir && existsSync(platformPath.join(resourceDir, binaryName))) {
        resolvedRtkPath = resourceDir;
        return resolvedRtkPath;
    }

    // 2. Development mode: vendor/rtk/<platform>-<arch>/rtk
    const platform = process.platform; // darwin, linux, win32
    const arch = process.arch; // arm64, x64
    const __dirname = path.dirname(fileURLToPath(import.meta.url));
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

/** Scan only assignments and the first word, not every argument in a huge tool input. */
function firstInvocationWord(command: string): RegExpExecArray | null {
    const words = /\S+/g;
    let word = words.exec(command);
    while (word && /^[A-Za-z_]\w*=/.test(word[0])) {
        if (/["'\\]/.test(word[0])) return null;
        word = words.exec(command);
    }
    return word;
}

/**
 * Extract the leading binary name from a simple command string.
 * Returns null for compound commands that RTK cannot wrap.
 */
function extractLeadingInvocation(command: string): { binary: string; envPrefix: string; invocation: string } | null {
    const trimmed = command.trim();

    // Reject compound commands outright
    if (COMPOUND_CHARS.test(trimmed)) return null;

    // Handle env-variable prefixes like "FOO=bar git status"
    // Quoted assignments cannot be safely split by a partial shell parser.
    const word = firstInvocationWord(trimmed);
    const binary = word?.[0];
    if (!binary) return null;
    // RTK accepts subcommand names, not arbitrary executable paths. Dropping
    // an explicitly chosen path would change which program the user executes.
    if (binary.includes('/') || binary.includes('\\')) return null;
    const start = word!.index;
    return { binary, envPrefix: trimmed.slice(0, start), invocation: trimmed.slice(start) };
}

function getRtkInvocationPrefix(rtkDir: string): string | null {
    const isWin = process.platform === 'win32';
    const binary = (isWin ? path.win32 : path).join(rtkDir, isWin ? 'rtk.exe' : 'rtk');
    const shell = getShellInfo().type;
    if (shell === 'powershell') return `& '${binary.split("'").join("''")}' `;
    // cmd is not selected by getShellInfo; do not invent an invocation grammar
    // for a legacy shell. The unchanged command remains executable normally.
    if (shell === 'cmd') return null;
    return `${shellQuote(isWin ? binary.split('\\').join('/') : binary)} `;
}

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------

/**
 * Whether RTK is on: Settings → Token Savings → RTK
 * (settings.advanced.rtkEnabled, default on). server.ts installs the check
 * that reads the stored settings; off, no command is rewritten and a Go
 * turn's native Bash gets no RTK config.
 */
let rtkEnabledCheck: () => boolean = () => true;

export function setRtkEnabledCheck(check: () => boolean): void {
    rtkEnabledCheck = check;
}

function rtkEnabled(): boolean {
    try {
        return rtkEnabledCheck();
    } catch {
        return true;
    }
}

/**
 * If the command is a simple invocation of an RTK-supported tool and the RTK
 * binary is available, return the command prefixed with `rtk`.
 * Otherwise return the command unchanged.
 */
export function maybeApplyRtk(command: string): string {
    if (getWorkspaceHostId() !== null || !rtkEnabled()) return command;
    const rtkDir = getRtkBinaryDir();
    if (!rtkDir) return command;

    const parsed = extractLeadingInvocation(command);
    if (!parsed || !RTK_SUPPORTED_BINARIES.has(parsed.binary)) return command;
    if (parsed.envPrefix && getShellInfo().type !== 'bash') return command;
    const prefix = getRtkInvocationPrefix(rtkDir);
    return prefix ? `${parsed.envPrefix}${prefix}${parsed.invocation}` : command;
}

/**
 * Check if a command was RTK-prefixed (used by toolResultCleaner to skip
 * redundant post-processing).
 */
export function isRtkPrefixed(command: string): boolean {
    if (getWorkspaceHostId() !== null) return false;
    const rtkDir = getRtkBinaryDir();
    if (!rtkDir) return false;
    const prefix = getRtkInvocationPrefix(rtkDir);
    if (!prefix) return false;
    const trimmed = command.trim();
    if (trimmed.startsWith(prefix)) return true;
    const word = firstInvocationWord(trimmed);
    return getShellInfo().type === 'bash' && !!word && trimmed.slice(word.index).startsWith(prefix);
}

/**
 * What a Go turn's native Bash needs to apply RTK itself
 * (go-bridge(turns): native_bash.go): the bash invocation prefix and the
 * tracking database. Null when RTK is off for this turn (remote workspace,
 * no binary, a non-bash shell); Go then never rewrites a command.
 */
export function rtkNativeConfig(): { prefix: string; dbPath: string } | null {
    if (getWorkspaceHostId() !== null || !rtkEnabled()) return null;
    if (getShellInfo().type !== 'bash') return null;
    const rtkDir = getRtkBinaryDir();
    if (!rtkDir) return null;
    const prefix = getRtkInvocationPrefix(rtkDir);
    return prefix ? { prefix, dbPath: getRtkDbPath() } : null;
}
