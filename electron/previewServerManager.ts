import { spawn, ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import net from 'node:net';
import http from 'node:http';
import type { PreviewProjectType, PreviewServerStatus } from './database-schema';

export interface ProjectConfig {
    type: PreviewProjectType;
    command: string;
    args: string[];
    readyPattern: RegExp;
    defaultPort: number;
    /** If true, use built-in server instead of spawning external process */
    useBuiltIn?: boolean;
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

interface ServerInstance {
    process?: ChildProcess;
    httpServer?: http.Server;
    info: PreviewServerInfo;
}

class PreviewServerManager {
    private servers = new Map<string, ServerInstance>();
    private callbacks = new Set<PreviewServerCallback>();

    /**
     * Get the path to a local binary in node_modules/.bin/
     * Returns the appropriate path for the current platform
     */
    private getLocalBinaryPath(workspacePath: string, binaryName: string): string | null {
        const isWindows = process.platform === 'win32';
        const binDir = path.join(workspacePath, 'node_modules', '.bin');

        if (isWindows) {
            // On Windows, try .cmd first, then .exe
            const cmdPath = path.join(binDir, `${binaryName}.cmd`);
            if (fs.existsSync(cmdPath)) return cmdPath;
            const exePath = path.join(binDir, `${binaryName}.exe`);
            if (fs.existsSync(exePath)) return exePath;
        } else {
            // On Unix, the binary is directly in .bin/
            const binPath = path.join(binDir, binaryName);
            if (fs.existsSync(binPath)) return binPath;
        }

        return null;
    }

    detectProjectType(workspacePath: string): ProjectConfig {
        const packageJsonPath = path.join(workspacePath, 'package.json');

        if (fs.existsSync(packageJsonPath)) {
            try {
                const packageJson = JSON.parse(fs.readFileSync(packageJsonPath, 'utf8'));
                const deps = { ...packageJson.dependencies, ...packageJson.devDependencies };

                // Check for Vite
                if (deps?.vite) {
                    const viteBin = this.getLocalBinaryPath(workspacePath, 'vite');
                    if (viteBin) {
                        return {
                            type: 'vite',
                            command: viteBin,
                            args: ['--port'],
                            readyPattern: /Local:\s+http:\/\/localhost:(\d+)/,
                            defaultPort: 5173,
                        };
                    }
                }

                // Check for Next.js
                if (deps?.next) {
                    const nextBin = this.getLocalBinaryPath(workspacePath, 'next');
                    if (nextBin) {
                        return {
                            type: 'nextjs',
                            command: nextBin,
                            args: ['dev', '-p'],
                            readyPattern: /ready.*http:\/\/localhost:(\d+)|Local:\s+http:\/\/localhost:(\d+)/,
                            defaultPort: 3000,
                        };
                    }
                }

                // Check for Create React App
                if (deps?.['react-scripts']) {
                    const craBin = this.getLocalBinaryPath(workspacePath, 'react-scripts');
                    if (craBin) {
                        return {
                            type: 'create-react-app',
                            command: craBin,
                            args: ['start'],
                            readyPattern: /Compiled successfully|On Your Network/,
                            defaultPort: 3000,
                        };
                    }
                }
            } catch (e) {
                console.error('Failed to parse package.json:', e);
            }
        }

        // Check for static HTML - use built-in server
        if (fs.existsSync(path.join(workspacePath, 'index.html'))) {
            return {
                type: 'static',
                command: '',
                args: [],
                readyPattern: /^$/,
                defaultPort: 3000,
                useBuiltIn: true,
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

    /**
     * Built-in static file server using Node.js http module
     * No external dependencies required
     */
    private startBuiltInStaticServer(workspaceId: string, workspacePath: string, port: number): Promise<PreviewServerInfo> {
        const info: PreviewServerInfo = {
            workspaceId,
            workspacePath,
            port,
            url: `http://localhost:${port}`,
            projectType: 'static',
            command: 'built-in static server',
            pid: null,
            status: 'starting',
        };

        this.notifyCallbacks(info);

        return new Promise((resolve, reject) => {
            const mimeTypes: Record<string, string> = {
                '.html': 'text/html',
                '.htm': 'text/html',
                '.css': 'text/css',
                '.js': 'text/javascript',
                '.mjs': 'text/javascript',
                '.json': 'application/json',
                '.png': 'image/png',
                '.jpg': 'image/jpeg',
                '.jpeg': 'image/jpeg',
                '.gif': 'image/gif',
                '.svg': 'image/svg+xml',
                '.ico': 'image/x-icon',
                '.webp': 'image/webp',
                '.woff': 'font/woff',
                '.woff2': 'font/woff2',
                '.ttf': 'font/ttf',
                '.eot': 'application/vnd.ms-fontobject',
                '.otf': 'font/otf',
                '.mp4': 'video/mp4',
                '.webm': 'video/webm',
                '.mp3': 'audio/mpeg',
                '.wav': 'audio/wav',
                '.pdf': 'application/pdf',
                '.txt': 'text/plain',
                '.xml': 'application/xml',
                '.wasm': 'application/wasm',
            };

            const server = http.createServer((req, res) => {
                // Add CORS headers for iframe embedding
                res.setHeader('Access-Control-Allow-Origin', '*');
                res.setHeader('Access-Control-Allow-Methods', 'GET, HEAD, OPTIONS');
                res.setHeader('Access-Control-Allow-Headers', '*');

                // Handle preflight
                if (req.method === 'OPTIONS') {
                    res.writeHead(204);
                    res.end();
                    return;
                }

                try {
                    let urlPath = req.url || '/';

                    // Remove query string
                    const queryIndex = urlPath.indexOf('?');
                    if (queryIndex !== -1) {
                        urlPath = urlPath.substring(0, queryIndex);
                    }

                    // Decode URL and normalize path
                    try {
                        urlPath = decodeURIComponent(urlPath);
                    } catch {
                        res.writeHead(400);
                        res.end('Bad Request');
                        return;
                    }

                    if (urlPath === '/') {
                        urlPath = '/index.html';
                    }

                    // Security: prevent directory traversal
                    const safePath = path.normalize(urlPath).replace(/^(\.\.(\/|\\|$))+/, '');
                    const filePath = path.join(workspacePath, safePath);

                    // Ensure the file is within the workspace
                    const resolvedWorkspace = path.resolve(workspacePath);
                    const resolvedFile = path.resolve(filePath);
                    if (!resolvedFile.startsWith(resolvedWorkspace)) {
                        res.writeHead(403);
                        res.end('Forbidden');
                        return;
                    }

                    fs.stat(filePath, (err, stats) => {
                        if (err || !stats.isFile()) {
                            // Try index.html for SPA support
                            const indexPath = path.join(workspacePath, 'index.html');
                            fs.readFile(indexPath, (indexErr, data) => {
                                if (indexErr) {
                                    res.writeHead(404, { 'Content-Type': 'text/plain' });
                                    res.end('Not Found');
                                } else {
                                    res.writeHead(200, {
                                        'Content-Type': 'text/html; charset=utf-8',
                                        'Cache-Control': 'no-cache',
                                    });
                                    res.end(data);
                                }
                            });
                            return;
                        }

                        const ext = path.extname(filePath).toLowerCase();
                        const contentType = mimeTypes[ext] || 'application/octet-stream';

                        fs.readFile(filePath, (readErr, data) => {
                            if (readErr) {
                                res.writeHead(500, { 'Content-Type': 'text/plain' });
                                res.end('Internal Server Error');
                                return;
                            }

                            res.writeHead(200, {
                                'Content-Type': contentType,
                                'Cache-Control': 'no-cache',
                            });
                            res.end(data);
                        });
                    });
                } catch (e) {
                    console.error(`[Preview ${workspaceId}] Request error:`, e);
                    res.writeHead(500, { 'Content-Type': 'text/plain' });
                    res.end('Internal Server Error');
                }
            });

            server.on('error', (error: NodeJS.ErrnoException) => {
                console.error(`[Preview ${workspaceId}] Server error:`, error);
                info.status = 'error';
                info.lastError = error.message;
                this.notifyCallbacks(info);
                reject(error);
            });

            // Keep track of active connections for debugging
            server.on('connection', socket => {
                console.log(`[Preview ${workspaceId}] New connection from ${socket.remoteAddress}`);
            });

            // Use 127.0.0.1 explicitly to ensure IPv4 (consistent with findAvailablePort)
            server.listen(port, '127.0.0.1', () => {
                const address = server.address();
                console.log(`[Preview ${workspaceId}] Server listening on:`, address);
                console.log(`[Preview ${workspaceId}] Serving files from: ${workspacePath}`);

                // Verify index.html exists
                const indexPath = path.join(workspacePath, 'index.html');
                if (fs.existsSync(indexPath)) {
                    console.log(`[Preview ${workspaceId}] index.html found at: ${indexPath}`);
                } else {
                    console.warn(`[Preview ${workspaceId}] Warning: index.html not found at: ${indexPath}`);
                }

                info.status = 'running';
                this.servers.set(workspaceId, { httpServer: server, info });
                this.notifyCallbacks(info);
                console.log(`[Preview ${workspaceId}] Built-in static server running at http://localhost:${port}`);
                resolve(info);
            });
        });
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
                lastError: 'Could not detect project type. Ensure you have a package.json with dependencies installed, or an index.html file.',
            };
            this.notifyCallbacks(info);
            throw new Error(info.lastError);
        }

        const port = await this.findAvailablePort(config.defaultPort);

        // Use built-in server for static files
        if (config.useBuiltIn) {
            return this.startBuiltInStaticServer(workspaceId, workspacePath, port);
        }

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

        const { process: child, httpServer, info } = server;

        // Handle built-in HTTP server
        if (httpServer) {
            return new Promise(resolve => {
                httpServer.close(() => {
                    info.status = 'stopped';
                    this.notifyCallbacks(info);
                    this.servers.delete(workspaceId);
                    console.log(`[Preview ${workspaceId}] Built-in static server stopped`);
                    resolve(true);
                });
            });
        }

        // Handle spawned process
        if (child) {
            return new Promise(resolve => {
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

        return false;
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
