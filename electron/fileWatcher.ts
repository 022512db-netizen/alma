import { watch, type FSWatcher } from 'chokidar';
import path from 'node:path';
import fs from 'node:fs/promises';

export type FileChangeEventType = 'add' | 'change' | 'unlink' | 'addDir' | 'unlinkDir';

export interface FileChangeEvent {
    type: FileChangeEventType;
    path: string; // Relative to workspace root
    timestamp: string;
}

export interface FileTreeNode {
    name: string;
    path: string; // Relative to workspace root
    type: 'file' | 'directory';
    children?: FileTreeNode[];
    size?: number;
    modifiedAt?: string;
}

type FileChangeCallback = (event: FileChangeEvent) => void;

class WorkspaceFileWatcher {
    private watchers = new Map<string, FSWatcher>();
    private watcherReady = new Map<string, boolean>();
    private callbacks = new Map<string, Set<FileChangeCallback>>();

    startWatching(workspaceId: string, workspacePath: string, callback: FileChangeCallback): void {
        // Add callback to the set for this workspace
        if (!this.callbacks.has(workspaceId)) {
            this.callbacks.set(workspaceId, new Set());
        }
        this.callbacks.get(workspaceId)!.add(callback);

        // If already watching this workspace, just add the callback
        if (this.watchers.has(workspaceId)) {
            return;
        }

        const watcher = watch(workspacePath, {
            ignored: [
                /(^|[/\\])\../, // dotfiles
                /node_modules/,
                /\.git/,
                /dist/,
                /build/,
                /\.next/,
                /\.cache/,
            ],
            persistent: true,
            ignoreInitial: true,
            // Use native file system events (FSEvents on macOS, inotify on Linux)
            // instead of polling for better performance
            usePolling: false,
            awaitWriteFinish: {
                stabilityThreshold: 300,
                pollInterval: 100,
            },
        });

        const notifyCallbacks = (type: FileChangeEventType, filePath: string) => {
            const relativePath = path.relative(workspacePath, filePath);
            console.log(`[FileWatcher] ${workspaceId}: ${type} - ${relativePath}`);
            const event: FileChangeEvent = {
                type,
                path: relativePath,
                timestamp: new Date().toISOString(),
            };

            const callbacks = this.callbacks.get(workspaceId);
            if (callbacks) {
                callbacks.forEach(cb => cb(event));
            }
        };

        watcher
            .on('ready', () => {
                this.watcherReady.set(workspaceId, true);
                console.log(`[FileWatcher] Watcher ready for workspace ${workspaceId}`);
            })
            .on('add', filePath => notifyCallbacks('add', filePath))
            .on('change', filePath => notifyCallbacks('change', filePath))
            .on('unlink', filePath => notifyCallbacks('unlink', filePath))
            .on('addDir', filePath => notifyCallbacks('addDir', filePath))
            .on('unlinkDir', filePath => notifyCallbacks('unlinkDir', filePath))
            .on('error', error => {
                console.error(`[FileWatcher] Error for workspace ${workspaceId}:`, error);
            });

        this.watchers.set(workspaceId, watcher);
        this.watcherReady.set(workspaceId, false);
        console.log(`[FileWatcher] Started watching workspace ${workspaceId} at ${workspacePath}`);
    }

    removeCallback(workspaceId: string, callback: FileChangeCallback): void {
        const callbacks = this.callbacks.get(workspaceId);
        if (callbacks) {
            callbacks.delete(callback);
            // If no more callbacks, stop watching
            if (callbacks.size === 0) {
                this.stopWatching(workspaceId);
            }
        }
    }

    stopWatching(workspaceId: string): void {
        const watcher = this.watchers.get(workspaceId);
        if (watcher) {
            watcher.close();
            this.watchers.delete(workspaceId);
            this.watcherReady.delete(workspaceId);
            this.callbacks.delete(workspaceId);
            console.log(`[FileWatcher] Stopped watching workspace ${workspaceId}`);
        }
    }

    isWatching(workspaceId: string): boolean {
        return this.watchers.has(workspaceId);
    }

    stopAll(): void {
        for (const [workspaceId] of this.watchers) {
            this.stopWatching(workspaceId);
        }
    }
}

// Build file tree for a workspace directory
export async function buildFileTree(workspacePath: string, relativePath: string = ''): Promise<FileTreeNode[]> {
    const fullPath = path.join(workspacePath, relativePath);
    const entries = await fs.readdir(fullPath, { withFileTypes: true });

    const nodes: FileTreeNode[] = [];

    for (const entry of entries) {
        // Skip hidden files and common build directories
        if (
            entry.name.startsWith('.') ||
            entry.name === 'node_modules' ||
            entry.name === 'dist' ||
            entry.name === 'build' ||
            entry.name === '.next' ||
            entry.name === '.cache'
        ) {
            continue;
        }

        const entryRelativePath = path.join(relativePath, entry.name);
        const entryFullPath = path.join(fullPath, entry.name);

        if (entry.isDirectory()) {
            const children = await buildFileTree(workspacePath, entryRelativePath);
            nodes.push({
                name: entry.name,
                path: entryRelativePath,
                type: 'directory',
                children,
            });
        } else if (entry.isFile()) {
            try {
                const stats = await fs.stat(entryFullPath);
                nodes.push({
                    name: entry.name,
                    path: entryRelativePath,
                    type: 'file',
                    size: stats.size,
                    modifiedAt: stats.mtime.toISOString(),
                });
            } catch {
                // Skip files we can't stat
                nodes.push({
                    name: entry.name,
                    path: entryRelativePath,
                    type: 'file',
                });
            }
        }
    }

    // Sort: directories first, then files, both alphabetically
    nodes.sort((a, b) => {
        if (a.type !== b.type) {
            return a.type === 'directory' ? -1 : 1;
        }
        return a.name.localeCompare(b.name);
    });

    return nodes;
}

// Get file content with language detection
export async function getFileContent(workspacePath: string, relativePath: string): Promise<{ content: string; language: string }> {
    const fullPath = path.join(workspacePath, relativePath);

    // Security check: ensure path is within workspace
    const resolvedPath = path.resolve(fullPath);
    const resolvedWorkspace = path.resolve(workspacePath);
    if (!resolvedPath.startsWith(resolvedWorkspace)) {
        throw new Error('Path traversal detected');
    }

    const content = await fs.readFile(fullPath, 'utf8');
    const language = detectLanguage(relativePath);

    return { content, language };
}

// Detect language from file extension
function detectLanguage(filePath: string): string {
    const ext = path.extname(filePath).toLowerCase();
    const languageMap: Record<string, string> = {
        '.ts': 'typescript',
        '.tsx': 'tsx',
        '.js': 'javascript',
        '.jsx': 'jsx',
        '.json': 'json',
        '.html': 'html',
        '.htm': 'html',
        '.css': 'css',
        '.scss': 'scss',
        '.sass': 'sass',
        '.less': 'less',
        '.md': 'markdown',
        '.mdx': 'mdx',
        '.py': 'python',
        '.rb': 'ruby',
        '.go': 'go',
        '.rs': 'rust',
        '.java': 'java',
        '.kt': 'kotlin',
        '.swift': 'swift',
        '.c': 'c',
        '.cpp': 'cpp',
        '.h': 'c',
        '.hpp': 'cpp',
        '.cs': 'csharp',
        '.php': 'php',
        '.sql': 'sql',
        '.sh': 'bash',
        '.bash': 'bash',
        '.zsh': 'bash',
        '.yaml': 'yaml',
        '.yml': 'yaml',
        '.toml': 'toml',
        '.xml': 'xml',
        '.svg': 'svg',
        '.vue': 'vue',
        '.svelte': 'svelte',
    };

    return languageMap[ext] || 'plaintext';
}

// Create an empty file (touch) - creates parent directories if needed
export async function touchFile(workspacePath: string, relativePath: string): Promise<{ created: boolean }> {
    const fullPath = path.join(workspacePath, relativePath);

    // Security check: ensure path is within workspace
    const resolvedPath = path.resolve(fullPath);
    const resolvedWorkspace = path.resolve(workspacePath);
    if (!resolvedPath.startsWith(resolvedWorkspace)) {
        throw new Error('Path traversal detected');
    }

    // Check if file already exists
    try {
        await fs.access(fullPath);
        // File exists, don't overwrite
        return { created: false };
    } catch {
        // File doesn't exist, create it
    }

    // Create parent directories if needed
    const parentDir = path.dirname(fullPath);
    await fs.mkdir(parentDir, { recursive: true });

    // Create empty file
    await fs.writeFile(fullPath, '');

    return { created: true };
}

// Singleton instance
export const workspaceFileWatcher = new WorkspaceFileWatcher();
