import { execSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as path from 'node:path';

export interface ShellInfo {
    path: string;
    args: string[];
    type: 'bash' | 'powershell' | 'cmd';
}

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
 * Get Git Bash path from Windows registry
 */
function getGitBashFromRegistry(): string | null {
    try {
        const regQuery = execSync('reg query "HKEY_LOCAL_MACHINE\\SOFTWARE\\GitForWindows" /v InstallPath', {
            encoding: 'utf8',
            stdio: ['pipe', 'pipe', 'ignore'],
        });
        const match = regQuery.match(/InstallPath\s+REG_SZ\s+(.+)/);
        if (match) {
            const bashPath = path.join(match[1].trim(), 'bin', 'bash.exe');
            if (fs.existsSync(bashPath)) return bashPath;
        }
    } catch {
        // Registry query failed
    }
    return null;
}

/**
 * Get Git Bash path by inferring from `where git` command
 */
function getGitBashFromPath(): string | null {
    try {
        const gitPath = execSync('where git', { encoding: 'utf8', stdio: ['pipe', 'pipe', 'ignore'] })
            .trim()
            .split('\n')[0];
        if (gitPath) {
            // gitPath: C:\Program Files\Git\cmd\git.exe
            // bashPath: C:\Program Files\Git\bin\bash.exe
            const gitDir = path.dirname(path.dirname(gitPath));
            const bashPath = path.join(gitDir, 'bin', 'bash.exe');
            if (fs.existsSync(bashPath)) return bashPath;
        }
    } catch {
        // git not in PATH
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
 * Priority: Registry > PATH inference > Common paths
 */
export function getWindowsGitBashPath(): string | null {
    return getGitBashFromRegistry() || getGitBashFromPath() || getGitBashFromCommonPaths();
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
 * - Windows: Prefers Git Bash, falls back to PowerShell
 */
export function getShellInfo(): ShellInfo {
    if (cachedShellInfo) return cachedShellInfo;

    if (process.platform === 'win32') {
        const powershell: ShellInfo = {
            path: 'powershell.exe',
            args: ['-NoProfile', '-Command'],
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
 * - Windows: Git Bash (preferred) or PowerShell
 */
export function getInteractiveShell(): string {
    if (process.platform === 'win32') {
        const gitBashPath = getWindowsGitBashPath();
        return gitBashPath || 'powershell.exe';
    }
    return process.env.SHELL || '/bin/bash';
}

/**
 * Clear the cached shell info (useful for testing or after installing Git)
 */
export function clearShellCache(): void {
    cachedShellInfo = null;
}
