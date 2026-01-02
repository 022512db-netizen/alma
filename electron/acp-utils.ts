/**
 * ACP Utilities
 *
 * Helper functions for ACP (Agent Communication Protocol) providers
 */

import { execSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import path from 'node:path';

/**
 * Resolve the actual executable path for an ACP command on Windows.
 *
 * On Windows, npm installs create `.cmd` batch wrapper scripts that invoke node
 * to run the JavaScript entry file. However, some packages like @zed-industries/codex-acp
 * include native binaries that can be called directly. Using the native binary
 * avoids timeout issues that occur when spawning through the batch wrapper.
 *
 * @param command - The command name (e.g., 'codex-acp')
 * @returns The resolved executable path, or the original command if resolution fails
 */
export function resolveWindowsAcpCommand(command: string): string {
    // Only apply Windows-specific resolution on Windows
    if (process.platform !== 'win32') {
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
