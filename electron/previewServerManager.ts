import { spawn, ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import net from 'node:net';
import type { PreviewProjectType, PreviewServerStatus } from './database-schema';

export interface ProjectConfig {
    type: PreviewProjectType;
    command: string;
    args: string[];
    readyPattern: RegExp;
    defaultPort: number;
}

export interface PreviewServerInfo {
    workspaceId: string;
    workspacePath: string;
    port: number;
    url: string;
    projectType: PreviewProjectType;
    command: string;
    pid: number | null;
    status: PreviewServerStatus;
    lastError?: string;
}

type PreviewServerCallback = (info: PreviewServerInfo) => void;

class PreviewServerManager {
    private servers = new Map<string, { process: ChildProcess; info: PreviewServerInfo }>();
    private callbacks = new Set<PreviewServerCallback>();

    detectProjectType(workspacePath: string): ProjectConfig {
        const packageJsonPath = path.join(workspacePath, 'package.json');

        if (fs.existsSync(packageJsonPath)) {
            try {
                const packageJson = JSON.parse(fs.readFileSync(packageJsonPath, 'utf8'));
                const deps = { ...packageJson.dependencies, ...packageJson.devDependencies };

                // Check for Vite
                if (deps?.vite) {
                    return {
                        type: 'vite',
                        command: 'npx',
                        args: ['vite', '--port'],
                        readyPattern: /Local:\s+http:\/\/localhost:(\d+)/,
                        defaultPort: 5173,
                    };
                }

                // Check for Next.js
                if (deps?.next) {
                    return {
                        type: 'nextjs',
                        command: 'npx',
                        args: ['next', 'dev', '-p'],
                        readyPattern: /ready.*http:\/\/localhost:(\d+)|Local:\s+http:\/\/localhost:(\d+)/,
                        defaultPort: 3000,
                    };
                }

                // Check for Create React App
                if (deps?.['react-scripts']) {
                    return {
                        type: 'create-react-app',
                        command: 'npx',
                        args: ['react-scripts', 'start'],
                        readyPattern: /Compiled successfully|On Your Network/,
                        defaultPort: 3000,
                    };
                }
            } catch (e) {
                console.error('Failed to parse package.json:', e);
            }
        }

        // Check for static HTML
        if (fs.existsSync(path.join(workspacePath, 'index.html'))) {
            return {
                type: 'static',
                command: 'npx',
                args: ['serve', '-l'],
                // serve outputs: "- Local:    http://localhost:3000" or "Accepting connections at http://localhost:3000"
                readyPattern: /(?:Local:\s+|Accepting connections at )http:\/\/localhost:(\d+)/,
                defaultPort: 3000,
            };
        }

        return {
            type: 'unknown',
            command: '',
            args: [],
            readyPattern: /^$/,
            defaultPort: 3000,
        };
    }

    async findAvailablePort(startPort: number): Promise<number> {
        const isPortAvailable = (port: number): Promise<boolean> => {
            return new Promise(resolve => {
                const server = net.createServer();
                server.once('error', () => resolve(false));
                server.once('listening', () => {
                    server.close();
                    resolve(true);
                });
                server.listen(port, '127.0.0.1');
            });
        };

        let port = startPort;
        while (port < startPort + 100) {
            if (await isPortAvailable(port)) {
                return port;
            }
            port++;
        }
        throw new Error('No available port found');
    }

    async startServer(workspaceId: string, workspacePath: string): Promise<PreviewServerInfo> {
        // Stop existing server if any
        if (this.servers.has(workspaceId)) {
            await this.stopServer(workspaceId);
        }

        const config = this.detectProjectType(workspacePath);

        if (config.type === 'unknown') {
            const info: PreviewServerInfo = {
                workspaceId,
                workspacePath,
                port: 0,
                url: '',
                projectType: 'unknown',
                command: '',
                pid: null,
                status: 'error',
                lastError: 'Could not detect project type. Ensure you have a package.json or index.html file.',
            };
            this.notifyCallbacks(info);
            throw new Error(info.lastError);
        }

        const port = await this.findAvailablePort(config.defaultPort);
        const fullArgs = [...config.args, String(port)];

        const info: PreviewServerInfo = {
            workspaceId,
            workspacePath,
            port,
            url: `http://localhost:${port}`,
            projectType: config.type,
            command: `${config.command} ${fullArgs.join(' ')}`,
            pid: null,
            status: 'starting',
        };

        this.notifyCallbacks(info);

        return new Promise((resolve, reject) => {
            const env = {
                ...process.env,
                PORT: String(port),
                BROWSER: 'none', // Prevent CRA from opening browser
                CI: 'true', // Suppress some prompts
            };

            const child = spawn(config.command, fullArgs, {
                cwd: workspacePath,
                env,
                shell: true,
                stdio: ['pipe', 'pipe', 'pipe'],
                detached: process.platform !== 'win32', // Create process group on Unix for proper cleanup
            });

            info.pid = child.pid || null;
            this.servers.set(workspaceId, { process: child, info });

            const timeout = setTimeout(() => {
                info.status = 'error';
                info.lastError = 'Server start timeout (60s)';
                this.notifyCallbacks(info);
                reject(new Error(info.lastError));
            }, 60000);

            const checkOutput = (data: Buffer) => {
                const output = data.toString();
                console.log(`[Preview ${workspaceId}]`, output);

                const match = output.match(config.readyPattern);
                if (match) {
                    clearTimeout(timeout);
                    // Extract port from regex match if available
                    const matchedPort = match[1] || match[2];
                    if (matchedPort) {
                        info.port = parseInt(matchedPort, 10);
                        info.url = `http://localhost:${info.port}`;
                    }
                    info.status = 'running';
                    this.notifyCallbacks(info);
                    resolve(info);
                }
            };

            child.stdout?.on('data', checkOutput);
            child.stderr?.on('data', checkOutput);

            child.on('error', error => {
                clearTimeout(timeout);
                info.status = 'error';
                info.lastError = error.message;
                this.notifyCallbacks(info);
                reject(error);
            });

            child.on('exit', code => {
                clearTimeout(timeout);
                if (info.status !== 'running') {
                    info.status = 'error';
                    info.lastError = `Process exited with code ${code}`;
                    this.notifyCallbacks(info);
                    reject(new Error(info.lastError));
                } else {
                    info.status = 'stopped';
                    this.notifyCallbacks(info);
                }
                this.servers.delete(workspaceId);
            });
        });
    }

    async stopServer(workspaceId: string): Promise<boolean> {
        const server = this.servers.get(workspaceId);
        if (!server) {
            return false;
        }

        return new Promise(resolve => {
            const { process: child, info } = server;

            // Kill the process tree
            if (child.pid) {
                try {
                    // On Windows, use taskkill; on Unix, kill the process group
                    if (process.platform === 'win32') {
                        spawn('taskkill', ['/pid', String(child.pid), '/f', '/t']);
                    } else {
                        process.kill(-child.pid, 'SIGTERM');
                    }
                } catch (e) {
                    // Process might already be dead
                    console.error('Error killing preview server:', e);
                }
            }

            child.kill('SIGTERM');

            // Force kill after timeout
            const forceKillTimeout = setTimeout(() => {
                child.kill('SIGKILL');
            }, 5000);

            child.once('exit', () => {
                clearTimeout(forceKillTimeout);
                info.status = 'stopped';
                info.pid = null;
                this.notifyCallbacks(info);
                this.servers.delete(workspaceId);
                resolve(true);
            });
        });
    }

    getServerInfo(workspaceId: string): PreviewServerInfo | undefined {
        return this.servers.get(workspaceId)?.info;
    }

    getServerStatus(workspaceId: string): PreviewServerStatus {
        return this.servers.get(workspaceId)?.info.status || 'stopped';
    }

    isRunning(workspaceId: string): boolean {
        const server = this.servers.get(workspaceId);
        return server?.info.status === 'running';
    }

    onStatusChange(callback: PreviewServerCallback): () => void {
        this.callbacks.add(callback);
        return () => this.callbacks.delete(callback);
    }

    private notifyCallbacks(info: PreviewServerInfo): void {
        this.callbacks.forEach(cb => cb(info));
    }

    async stopAll(): Promise<void> {
        const promises = Array.from(this.servers.keys()).map(id => this.stopServer(id));
        await Promise.all(promises);
    }
}

// Singleton instance
export const previewServerManager = new PreviewServerManager();
