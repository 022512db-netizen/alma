/**
 * ACP Utilities
 *
 * Helper functions for ACP (Agent Communication Protocol) providers
 */

import { execSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import path from 'node:path';
import { resolveSpawnableCommand, type SpawnableCommand } from './windows-spawn-utils';

/**
 * Resolve the actual executable path for an ACP command using `which` (Unix) or `where` (Windows).
 *
 * On Unix (macOS/Linux), this uses `which` to resolve the command to its full path.
 * This is necessary because child_process.spawn may not find commands in PATH
 * when running from an Electron app.
 *
 * On Windows, npm installs create `.cmd` batch wrapper scripts that invoke node
 * to run the JavaScript entry file. However, some packages like @zed-industries/codex-acp
 * include native binaries that can be called directly. Using the native binary
 * avoids timeout issues that occur when spawning through the batch wrapper.
 *
 * @param command - The command name (e.g., 'gemini', 'codex-acp')
 * @returns The resolved executable path, or the original command if resolution fails
 */
export function resolveAcpCommand(command: string): string {
    // If command is already an absolute path, return as-is
    if (path.isAbsolute(command)) {
        return command;
    }

    // Unix (macOS/Linux): Use `which -a` to resolve command path
    // Use `which -a` to find ALL matching executables, then pick the best one.
    // This is important because Electron's PATH may differ from the user's shell,
    // and an older binary (e.g. in ~/.local/bin) may shadow a newer npm-installed one.
    if (process.platform !== 'win32') {
        try {
            const allPaths = execSync(`which -a ${command}`, {
                encoding: 'utf-8',
                timeout: 5000,
                stdio: ['pipe', 'pipe', 'pipe'],
            })
                .trim()
                .split('\n')
                .filter(p => p && existsSync(p));

            if (allPaths.length > 0) {
                // Prefer npm/node-managed paths over standalone binaries,
                // as they tend to be more up-to-date
                const npmPath = allPaths.find(
                    p => p.includes('/node_modules/') || p.includes('/npm/') || p.includes('/node/') || p.includes('/pnpm/') || p.includes('/mise/')
                );
                const resolvedPath = npmPath || allPaths[0];
                console.log(`[ACP] Resolved '${command}' to: ${resolvedPath}` + (allPaths.length > 1 ? ` (from ${allPaths.length} candidates)` : ''));
                return resolvedPath;
            }
        } catch (error) {
            // `which` failed (command not found), return original
            console.log(`[ACP] Could not resolve '${command}' via which:`, error instanceof Error ? error.message : error);
        }
        return command;
    }

    // Map of commands to their native binary paths relative to npm global modules
    const nativeBinaryPaths: Record<string, string> = {
        'codex-acp': 'node_modules/@zed-industries/codex-acp/node_modules/@zed-industries/codex-acp-win32-x64/bin/codex-acp.exe',
    };

    // Only handle known commands that have native binaries
    const relativePath = nativeBinaryPaths[command];
    if (!relativePath) {
        return command;
    }

    try {
        // Try to find the npm global prefix
        // Method 1: Use 'where' command to find the .cmd wrapper, then resolve to native binary
        const whereOutput = execSync(`where ${command}`, { encoding: 'utf-8', timeout: 5000 }).trim();
        const cmdPath = whereOutput.split('\n')[0]?.trim();

        if (cmdPath && cmdPath.endsWith('.cmd')) {
            // The .cmd is typically at %APPDATA%\npm\codex-acp.cmd
            // The native binary is at %APPDATA%\npm\node_modules\@zed-industries\codex-acp\...
            const npmDir = path.dirname(cmdPath);
            const nativeExePath = path.join(npmDir, relativePath);

            if (existsSync(nativeExePath)) {
                console.log(`[ACP] Resolved ${command} to native binary: ${nativeExePath}`);
                return nativeExePath;
            }
        }

        // Method 2: Try npm root -g to get global node_modules path
        const npmRoot = execSync('npm root -g', { encoding: 'utf-8', timeout: 5000 }).trim();
        if (npmRoot) {
            const nativeExePath = path.join(npmRoot, relativePath.replace('node_modules/', ''));

            if (existsSync(nativeExePath)) {
                console.log(`[ACP] Resolved ${command} to native binary via npm root: ${nativeExePath}`);
                return nativeExePath;
            }
        }
    } catch (error) {
        // If resolution fails, just use the original command
        console.log(`[ACP] Could not resolve native binary for ${command}, using original:`, error instanceof Error ? error.message : error);
    }

    return command;
}

/**
 * @deprecated Use resolveAcpCommand instead. This alias exists for backward compatibility.
 */
export const resolveWindowsAcpCommand = resolveAcpCommand;

/**
 * Resolve an ACP command + args into a directly-spawnable `{command, args}` pair.
 *
 * Combines {@link resolveAcpCommand} (native-binary mapping / `which -a` resolution)
 * with the Windows spawn normalisation in {@link resolveSpawnableCommand} so the
 * result can be handed to a plain `spawn(command, args)` WITHOUT `shell: true`.
 * This matters because the ACP provider (@mcpc-tech/acp-ai-provider) spawns the
 * command with no shell, and modern Node (Electron 38 → Node 22) refuses to run a
 * `.cmd`/`.bat` wrapper directly — so on Windows a `.cmd` is routed through
 * `cmd.exe /c` and any MSYS2 POSIX path (`/c/Users/...`) is converted.
 *
 * No-op beyond resolveAcpCommand on macOS/Linux.
 */
export function resolveAcpSpawn(command: string, args: string[] = []): SpawnableCommand {
    return resolveSpawnableCommand(resolveAcpCommand(command), args);
}
