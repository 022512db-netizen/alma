import { spawn, execSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';

export interface BunRuntimeStatus {
    installed: boolean;
    installing: boolean;
    version?: string;
    path?: string;
    error?: string;
    progress?: string;
}

export interface BunInstallOptions {
    version?: string;
    forceReinstall?: boolean;
}

type StatusCallback = (status: BunRuntimeStatus) => void;

class BunRuntimeManager {
    private status: BunRuntimeStatus = {
        installed: false,
        installing: false,
    };
    private callbacks = new Set<StatusCallback>();
    private cachedBunPath: string | null = null;

    /**
     * Get common Bun installation paths for the current platform
     */
    private getCommonBunPaths(): string[] {
        const homeDir = os.homedir();
        const paths: string[] = [];

        if (process.platform === 'win32') {
            paths.push(path.join(homeDir, '.bun', 'bin', 'bun.exe'), path.join(process.env.LOCALAPPDATA || '', 'bun', 'bin', 'bun.exe'));
        } else {
            paths.push(path.join(homeDir, '.bun', 'bin', 'bun'), '/usr/local/bin/bun', '/opt/homebrew/bin/bun');
        }

        return paths;
    }

    /**
     * Try to find Bun in PATH using which/where command
     */
    private findBunInPath(): string | null {
        try {
            const command = process.platform === 'win32' ? 'where' : 'which';
            const result = execSync(`${command} bun`, {
                encoding: 'utf8',
                stdio: ['pipe', 'pipe', 'pipe'],
            }).trim();

            // 'where' on Windows may return multiple lines
            const firstPath = result.split('\n')[0].trim();
            if (firstPath && fs.existsSync(firstPath)) {
                return firstPath;
            }
        } catch {
            // Bun not found in PATH
        }
        return null;
    }

    /**
     * Find Bun binary path
     */
    getBunPath(): string | null {
        if (this.cachedBunPath && fs.existsSync(this.cachedBunPath)) {
            return this.cachedBunPath;
        }

        // Check PATH first
        const pathBun = this.findBunInPath();
        if (pathBun) {
            this.cachedBunPath = pathBun;
            return pathBun;
        }

        // Check common installation paths
        for (const bunPath of this.getCommonBunPaths()) {
            if (fs.existsSync(bunPath)) {
                this.cachedBunPath = bunPath;
                return bunPath;
            }
        }

        return null;
    }

    /**
     * Get Bun version
     */
    getBunVersion(bunPath: string): string | null {
        try {
            const result = execSync(`"${bunPath}" --version`, {
                encoding: 'utf8',
                stdio: ['pipe', 'pipe', 'pipe'],
            }).trim();
            return result;
        } catch {
            return null;
        }
    }

    /**
     * Detect Bun installation and update status
     */
    async detectInstallation(): Promise<BunRuntimeStatus> {
        const bunPath = this.getBunPath();

        if (bunPath) {
            const version = this.getBunVersion(bunPath);
            this.status = {
                installed: true,
                installing: false,
                version: version || undefined,
                path: bunPath,
            };
        } else {
            this.status = {
                installed: false,
                installing: false,
            };
        }

        this.notifyCallbacks();
        return this.status;
    }

    /**
     * Get current status
     */
    getStatus(): BunRuntimeStatus {
        return { ...this.status };
    }

    /**
     * Install Bun runtime
     */
    async installBun(options: BunInstallOptions = {}): Promise<void> {
        if (this.status.installing) {
            throw new Error('Bun installation is already in progress');
        }

        // Check if already installed
        if (!options.forceReinstall) {
            const bunPath = this.getBunPath();
            if (bunPath) {
                this.status = {
                    installed: true,
                    installing: false,
                    path: bunPath,
                    version: this.getBunVersion(bunPath) || undefined,
                };
                this.notifyCallbacks();
                return;
            }
        }

        this.status = {
            installed: false,
            installing: true,
            progress: 'Starting installation...',
        };
        this.notifyCallbacks();

        try {
            await this.runInstaller(options);

            // Clear cached path to force re-detection
            this.cachedBunPath = null;

            // Verify installation
            const bunPath = this.getBunPath();
            if (bunPath) {
                this.status = {
                    installed: true,
                    installing: false,
                    path: bunPath,
                    version: this.getBunVersion(bunPath) || undefined,
                };
            } else {
                throw new Error('Installation completed but Bun binary not found');
            }
        } catch (error) {
            this.status = {
                installed: false,
                installing: false,
                error: error instanceof Error ? error.message : 'Installation failed',
            };
        }

        this.notifyCallbacks();
    }

    /**
     * Run the Bun installer based on platform
     */
    private runInstaller(options: BunInstallOptions): Promise<void> {
        return new Promise((resolve, reject) => {
            const version = options.version || 'latest';

            if (process.platform === 'win32') {
                // Windows: Use PowerShell installer
                const script = `irm bun.sh/install.ps1 | iex`;
                const child = spawn('powershell', ['-Command', script], {
                    stdio: ['pipe', 'pipe', 'pipe'],
                    shell: true,
                });

                this.handleInstallerProcess(child, resolve, reject);
            } else {
                // macOS/Linux: Use bash installer
                let installCmd = 'curl -fsSL https://bun.sh/install | bash';
                if (version !== 'latest') {
                    installCmd = `curl -fsSL https://bun.sh/install | bash -s "bun-v${version}"`;
                }

                const child = spawn('bash', ['-c', installCmd], {
                    stdio: ['pipe', 'pipe', 'pipe'],
                    env: {
                        ...process.env,
                        // Ensure the installer doesn't try to modify shell profiles interactively
                        BUN_INSTALL: path.join(os.homedir(), '.bun'),
                    },
                });

                this.handleInstallerProcess(child, resolve, reject);
            }
        });
    }

    /**
     * Handle installer child process
     */
    private handleInstallerProcess(child: ReturnType<typeof spawn>, resolve: () => void, reject: (error: Error) => void): void {
        let stderr = '';

        child.stdout?.on('data', (data: Buffer) => {
            const text = data.toString();
            this.status.progress = text.trim().split('\n').pop() || this.status.progress;
            this.notifyCallbacks();
        });

        child.stderr?.on('data', (data: Buffer) => {
            const text = data.toString();
            stderr += text;
            // Some installers write progress to stderr
            if (!text.toLowerCase().includes('error')) {
                this.status.progress = text.trim().split('\n').pop() || this.status.progress;
                this.notifyCallbacks();
            }
        });

        child.on('error', (error: Error) => {
            reject(new Error(`Failed to start installer: ${error.message}`));
        });

        child.on('exit', (code: number | null) => {
            if (code === 0) {
                resolve();
            } else {
                reject(new Error(`Installer exited with code ${code}\n${stderr}`));
            }
        });
    }

    /**
     * Subscribe to status changes
     */
    onStatusChange(callback: StatusCallback): () => void {
        this.callbacks.add(callback);
        return () => this.callbacks.delete(callback);
    }

    /**
     * Notify all callbacks of status change
     */
    private notifyCallbacks(): void {
        const status = this.getStatus();
        this.callbacks.forEach(cb => cb(status));
    }
}

// Singleton instance
export const bunRuntime = new BunRuntimeManager();
