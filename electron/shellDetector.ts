import * as fs from 'node:fs';
import * as path from 'node:path';

export interface ShellInfo {
    path: string;
    args: string[];
    type: 'bash' | 'powershell' | 'cmd';
}

/** Basename of the PowerShell 7+ (PowerShell Core) executable. */
const PWSH_EXE = 'pwsh.exe';
/** Windows PowerShell 5.1 — always present, always the last resort. */
const LEGACY_POWERSHELL_EXE = 'powershell.exe';

let cachedShellInfo: ShellInfo | null = null;

export type WindowsShellPreference = 'auto' | 'gitbash' | 'powershell';
let windowsShellPreference: WindowsShellPreference = 'auto';

/**
 * Set the user's Windows shell preference (settings general.windowsShell).
 * 'auto' keeps the historical behavior: Git Bash when installed, PowerShell
 * otherwise. Resets the cached resolution so changes apply to the next spawn.
 */
export function configureWindowsShellPreference(pref: unknown): void {
    const next: WindowsShellPreference = pref === 'powershell' || pref === 'gitbash' ? pref : 'auto';
    if (next !== windowsShellPreference) {
        windowsShellPreference = next;
        cachedShellInfo = null;
    }
}

/**
 * Get Git Bash path by inferring from PATH without synchronously spawning
 * `where.exe` in Electron's main process.
 */
function getGitBashFromPath(): string | null {
    for (const directory of (process.env.PATH || '').split(path.delimiter).filter(Boolean)) {
        for (const name of ['git.exe', 'git.cmd']) {
            const gitPath = path.join(directory, name);
            if (!fs.existsSync(gitPath)) continue;
            // gitPath: C:\Program Files\Git\cmd\git.exe
            // bashPath: C:\Program Files\Git\bin\bash.exe
            const gitDir = path.dirname(path.dirname(gitPath));
            const bashPath = path.join(gitDir, 'bin', 'bash.exe');
            if (fs.existsSync(bashPath)) return bashPath;
        }
    }
    return null;
}

/**
 * Get Git Bash path by checking common installation locations
 */
function getGitBashFromCommonPaths(): string | null {
    const possiblePaths = [
        path.join(process.env.ProgramFiles || 'C:\\Program Files', 'Git', 'bin', 'bash.exe'),
        path.join(process.env['ProgramFiles(x86)'] || 'C:\\Program Files (x86)', 'Git', 'bin', 'bash.exe'),
        path.join(process.env.LOCALAPPDATA || '', 'Programs', 'Git', 'bin', 'bash.exe'),
        'C:\\Program Files\\Git\\bin\\bash.exe',
        'C:\\Program Files (x86)\\Git\\bin\\bash.exe',
    ];

    for (const p of possiblePaths) {
        if (p && fs.existsSync(p)) return p;
    }

    return null;
}

/**
 * Get Git Bash path on Windows
 * Priority: PATH inference > Common paths
 */
export function getWindowsGitBashPath(): string | null {
    return getGitBashFromPath() || getGitBashFromCommonPaths();
}

/**
 * Resolve the PowerShell executable on Windows. PowerShell 7 (`pwsh.exe`) is
 * a separate install that never replaces the built-in Windows PowerShell 5.1
 * (`powershell.exe`), so spawning `powershell.exe` by name silently ignores a
 * user's PowerShell 7 even when it is on PATH. Prefer `pwsh.exe` — first as
 * found on PATH (honours the user's own choice, including the MSIX/Store
 * alias under WindowsApps), then the MSI/winget default locations — and fall
 * back to `powershell.exe`, which every supported Windows ships with.
 *
 * `env` and `exists` are injectable so the resolution order is testable off
 * Windows; production callers use the defaults.
 */
export function getWindowsPowerShellPath(env: NodeJS.ProcessEnv = process.env, exists: (file: string) => boolean = fs.existsSync): string {
    for (const directory of (env.PATH || '').split(path.delimiter).filter(Boolean)) {
        const candidate = path.join(directory, PWSH_EXE);
        if (exists(candidate)) return candidate;
    }
    const commonPaths = [
        path.join(env.ProgramFiles || 'C:\\Program Files', 'PowerShell', '7', PWSH_EXE),
        path.join(env.ProgramFiles || 'C:\\Program Files', 'PowerShell', '7-preview', PWSH_EXE),
        path.join(env['ProgramFiles(x86)'] || 'C:\\Program Files (x86)', 'PowerShell', '7', PWSH_EXE),
        path.join(env.LOCALAPPDATA || '', 'Microsoft', 'WindowsApps', PWSH_EXE),
    ];
    for (const p of commonPaths) {
        if (p && exists(p)) return p;
    }
    return LEGACY_POWERSHELL_EXE;
}

/**
 * Whether a resolved shell path is PowerShell 7+ (`pwsh`) rather than the
 * built-in Windows PowerShell 5.1. Drives the syntax guidance in the system
 * prompt (`&&` / `||` chaining only exists in 7+).
 */
export function isPwsh(shellPath: string): boolean {
    return path.basename(shellPath).toLowerCase() === PWSH_EXE;
}

/**
 * Check if Git Bash is available on Windows
 */
export function isGitBashAvailable(): boolean {
    if (process.platform !== 'win32') return false;
    return getWindowsGitBashPath() !== null;
}

/**
 * Get the appropriate shell for the current platform
 * - macOS/Linux: Uses system bash or user's default shell
 * - Windows: Prefers Git Bash, falls back to PowerShell (pwsh 7+ when
 *   installed, otherwise Windows PowerShell 5.1)
 */
export function getShellInfo(): ShellInfo {
    if (cachedShellInfo) return cachedShellInfo;

    if (process.platform === 'win32') {
        const powershell: ShellInfo = {
            path: getWindowsPowerShellPath(),
            // Load the user's profile, like bash's `-l`: fnm/volta/conda and
            // similar tools put themselves on PATH from it.
            args: ['-Command'],
            type: 'powershell',
        };
        if (windowsShellPreference === 'powershell') {
            cachedShellInfo = powershell;
            return cachedShellInfo;
        }
        const gitBashPath = getWindowsGitBashPath();
        if (gitBashPath) {
            cachedShellInfo = {
                path: gitBashPath,
                args: ['-l', '-c'], // login shell, command
                type: 'bash',
            };
        } else {
            // Git Bash unavailable (or 'gitbash' preferred but missing) —
            // PowerShell is the dependable fallback.
            cachedShellInfo = powershell;
        }
    } else {
        // macOS or Linux
        cachedShellInfo = {
            path: process.env.SHELL || '/bin/bash',
            args: ['-l', '-c'], // login shell, command
            type: 'bash',
        };
    }

    return cachedShellInfo;
}

/**
 * Get the shell path for interactive terminal sessions
 * - macOS/Linux: User's default shell
 * - Windows: the same choice as tool commands (settings general.windowsShell)
 */
export function getInteractiveShell(): string {
    if (process.platform === 'win32') {
        return getShellInfo().path;
    }
    return process.env.SHELL || '/bin/bash';
}

/**
 * Clear the cached shell info (useful for testing or after installing Git)
 */
export function clearShellCache(): void {
    cachedShellInfo = null;
}
