/**
 * ACP Utilities
 *
 * Helper functions for ACP (Agent Communication Protocol) providers
 */

import { execSync } from 'node:child_process';
import { existsSync, openSync, readSync, closeSync } from 'node:fs';
import path from 'node:path';

/**
 * Result of resolving an ACP command for spawning.
 * When the resolved file is a script with a shebang (e.g. #!/usr/bin/env node),
 * `command` will be set to the interpreter and `prependArgs` will contain the script path.
 * This avoids ENOEXEC errors when using child_process.spawn() without shell: true.
 */
export interface ResolvedAcpCommand {
    command: string;
    prependArgs: string[];
}

/**
 * Parse a shebang line from a file to extract the interpreter command and its arguments.
 * Returns null if the file is not a script or the shebang cannot be parsed.
 *
 * Handles common shebang forms:
 * - #!/usr/bin/env node        → { interpreter: 'node', args: [] }
 * - #!/usr/bin/env -S node -x  → { interpreter: 'node', args: ['-x'] }
 * - #!/usr/bin/node             → { interpreter: '/usr/bin/node', args: [] }
 */
function parseShebang(filePath: string): { interpreter: string; args: string[] } | null {
    try {
        // Read just the first 256 bytes - enough for any shebang line
        const fd = openSync(filePath, 'r');
        const buf = Buffer.alloc(256);
        const bytesRead = readSync(fd, buf, 0, 256, 0);
        closeSync(fd);

        if (bytesRead < 2) return null;

        // Check for #! magic bytes
        if (buf[0] !== 0x23 || buf[1] !== 0x21) return null;

        // Extract the first line
        const header = buf.toString('utf-8', 0, bytesRead);
        const newlineIdx = header.indexOf('\n');
        const shebangLine = (newlineIdx >= 0 ? header.slice(2, newlineIdx) : header.slice(2)).trim();

        if (!shebangLine) return null;

        const parts = shebangLine.split(/\s+/);
        if (parts.length === 0) return null;

        // Handle /usr/bin/env style shebangs
        if (parts[0] === '/usr/bin/env' || parts[0]?.endsWith('/env')) {
            // Skip -S flag if present (e.g. #!/usr/bin/env -S node --flag)
            let idx = 1;
            if (parts[idx] === '-S') idx++;
            const interpreter = parts[idx];
            if (!interpreter) return null;
            return { interpreter, args: parts.slice(idx + 1) };
        }

        // Direct interpreter path (e.g. #!/usr/bin/node)
        return { interpreter: parts[0], args: parts.slice(1) };
    } catch {
        return null;
    }
}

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
 * Resolve an ACP command for use with child_process.spawn() (without shell: true).
 *
 * On Unix, npm `.bin/` stubs and many CLI tools are script files with shebangs
 * (e.g. `#!/usr/bin/env node`). Node's native `spawn()` calls `execve()` directly,
 * which can fail with ENOEXEC if the kernel cannot handle the script format.
 * Libraries like `cross-spawn` solve this, but third-party code (e.g. acp-ai-provider)
 * uses native `spawn()` internally.
 *
 * This function resolves the command path AND detects shebangs, returning the
 * interpreter as the command and the script path as a prepended argument.
 * Callers should use:
 *   spawn(resolved.command, [...resolved.prependArgs, ...originalArgs], ...)
 * or pass to createACPProvider({ command: resolved.command, args: [...resolved.prependArgs, ...originalArgs] })
 *
 * @param command - The command name (e.g., 'gemini', 'codex-acp', 'claude-code-acp')
 * @returns An object with `command` (the executable) and `prependArgs` (args to prepend)
 */
export function resolveAcpCommandForSpawn(command: string): ResolvedAcpCommand {
    const resolvedPath = resolveAcpCommand(command);

    // On Windows, shebang handling is not needed (cross-spawn or .cmd wrappers handle it)
    if (process.platform === 'win32') {
        return { command: resolvedPath, prependArgs: [] };
    }

    // Check if the resolved file is a script with a shebang
    try {
        if (!existsSync(resolvedPath)) {
            return { command: resolvedPath, prependArgs: [] };
        }

        const shebang = parseShebang(resolvedPath);
        if (shebang) {
            console.log(`[ACP] Detected shebang in '${resolvedPath}': ${shebang.interpreter} ${shebang.args.join(' ')}`);
            return {
                command: shebang.interpreter,
                prependArgs: [...shebang.args, resolvedPath],
            };
        }
    } catch (error) {
        console.log(`[ACP] Could not check shebang for '${resolvedPath}':`, error instanceof Error ? error.message : error);
    }

    return { command: resolvedPath, prependArgs: [] };
}
