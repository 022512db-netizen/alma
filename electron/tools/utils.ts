import fs from 'node:fs/promises';
import path from 'node:path';
import { spawn } from 'node:child_process';
import { performance } from 'node:perf_hooks';

export const WORKSPACE_ROOT = process.env.APP_ROOT ? path.resolve(process.env.APP_ROOT) : path.resolve(process.cwd());
export const DEFAULT_MAX_BYTES = 200_000;

export function ensureInsideWorkspace(resolved: string) {
    const normalizedRoot = path.resolve(WORKSPACE_ROOT);
    if (resolved === normalizedRoot) {
        return;
    }
    const rootWithSep = normalizedRoot.endsWith(path.sep) ? normalizedRoot : `${normalizedRoot}${path.sep}`;
    if (!resolved.startsWith(rootWithSep)) {
        throw new Error('Path is outside the workspace root.');
    }
}

export function resolveWorkspacePath(targetPath: string): string {
    if (!targetPath || !targetPath.trim()) {
        throw new Error('Path is required.');
    }
    const resolved = path.resolve(WORKSPACE_ROOT, targetPath);
    ensureInsideWorkspace(resolved);
    return resolved;
}

export function relativeToWorkspace(resolved: string): string {
    return path.relative(WORKSPACE_ROOT, resolved) || '.';
}

export async function assertFileExists(resolved: string) {
    try {
        const stat = await fs.stat(resolved);
        if (!stat.isFile()) {
            throw new Error('Target path is not a file.');
        }
    } catch (error) {
        if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
            throw new Error('File does not exist.');
        }
        throw error;
    }
}

export function truncateText(text: string, limit = DEFAULT_MAX_BYTES): { text: string; truncated: boolean } {
    if (text.length <= limit) {
        return { text, truncated: false };
    }
    return { text: `${text.slice(0, limit)}\n…`, truncated: true };
}

export function nthIndexOf(source: string, search: string, occurrence: number): number {
    if (!search) return -1;
    let index = -1;
    for (let i = 0; i < occurrence; i++) {
        index = source.indexOf(search, index + 1);
        if (index === -1) break;
    }
    return index;
}

export function formatDuration(start: number): number {
    return Math.round(performance.now() - start);
}

export function spawnCommand(command: string, args: string[], cwd: string): Promise<{ stdout: string; stderr: string; exitCode: number }> {
    return new Promise((resolve, reject) => {
        const child = spawn(command, args, { cwd, stdio: ['ignore', 'pipe', 'pipe'] });
        let stdout = '';
        let stderr = '';
        child.stdout?.on('data', chunk => {
            stdout += chunk.toString();
        });
        child.stderr?.on('data', chunk => {
            stderr += chunk.toString();
        });
        child.on('error', error => reject(error));
        child.on('close', code => {
            resolve({ stdout, stderr, exitCode: code ?? 0 });
        });
    });
}
