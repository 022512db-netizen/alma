#!/usr/bin/env node
/* eslint-disable @typescript-eslint/no-explicit-any, prettier/prettier */
/**
 * Alma Headless Server Entry Point
 *
 * Uses a two-phase startup for fast TUI connectivity:
 *   Phase 1: Instantly bind port + send IPC "server-ready" (~100ms)
 *   Phase 2: Lazy-import the full APIServer and mount it
 *
 * Environment variables:
 *   ALMA_HEADLESS   - Auto-set to '1' (do not change)
 *   ALMA_PORT       - Server listen port (default: 23001)
 *   ALMA_DATA_DIR   - Override user data directory
 *   ALMA_APP_PATH   - Override app path (for finding bundled resources)
 */

// Mark as headless BEFORE any other imports
process.env.ALMA_HEADLESS = '1';

import { createServer } from 'node:http';
import net from 'node:net';

const requestedPort = parseInt(process.env.ALMA_PORT || '23001', 10);

async function findAvailablePort(start: number): Promise<number> {
    return new Promise((resolve, reject) => {
        const server = net.createServer();
        server.listen(start, '127.0.0.1', () => {
            server.close(() => resolve(start));
        });
        server.on('error', (err: NodeJS.ErrnoException) => {
            if (err.code === 'EADDRINUSE') {
                resolve(findAvailablePort(start + 1));
            } else {
                reject(err);
            }
        });
    });
}

async function main() {
    // Phase 1: Bind port immediately with a placeholder handler.
    // Requests arriving before the full server is ready get a 503.
    const port = await findAvailablePort(requestedPort);

    let fullApp: any = null;
    const earlyServer = createServer((req, res) => {
        if (fullApp) {
            // Full server mounted — delegate
            fullApp(req, res);
        } else {
            // Still loading — return 503 so the TUI/client retries
            res.writeHead(503, { 'Content-Type': 'application/json' });
            res.end(JSON.stringify({ status: 'starting', message: 'Server is initializing...' }));
        }
    });

    earlyServer.listen(port, '127.0.0.1', () => {
        console.log(`[alma-server] Listening on http://localhost:${port} (initializing...)`);

        // Notify TUI immediately — it can connect and will see "Connecting" until ready
        if (process.send) {
            process.send({ type: 'server-ready', port });
        }
    });

    // Phase 2: Lazy-import the full server (parses the heavy bundle)
    try {
        const { APIServer } = await import('../server.js');
        const apiServer = new APIServer(port);

        // Initialize database, plugins, etc.
        const actualPort = await apiServer.start();

        // Mount the full Express app — subsequent requests go through it
        fullApp = apiServer.getExpressApp();

        // Transfer the WebSocket upgrade handling to the real server
        const wsServer = apiServer.getHttpServer();
        if (wsServer) {
            // Re-emit pending upgrade events to the real WS handler
            earlyServer.on('upgrade', (req, socket, head) => {
                wsServer.emit('upgrade', req, socket, head);
            });
        }

        console.log(`[alma-server] Ready on http://localhost:${actualPort}`);
    } catch (err: any) {
        const msg = err?.message || String(err);
        if (msg.includes('NODE_MODULE_VERSION') || msg.includes('was compiled against a different')) {
            console.error(
                '[alma-server] Native module ABI mismatch!\n' +
                '  Native modules (better-sqlite3, node-pty) are compiled for Electron,\n' +
                '  but headless mode needs them compiled for Node.js.\n\n' +
                '  Fix: run "pnpm rebuild:node" then try again.\n' +
                '  (To switch back to Electron dev: "pnpm postinstall")'
            );
        } else {
            console.error('[alma-server] Failed to start:', err);
        }
        process.exit(1);
    }

    // Graceful shutdown
    const shutdown = () => {
        console.log('\n[alma-server] Shutting down...');
        process.exit(0);
    };
    process.on('SIGINT', shutdown);
    process.on('SIGTERM', shutdown);
}

main();
