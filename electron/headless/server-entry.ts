#!/usr/bin/env node
/* eslint-disable @typescript-eslint/no-explicit-any, prettier/prettier */
/**
 * Alma Headless Server Entry Point
 *
 * Environment variables:
 *   ALMA_HEADLESS   - Auto-set to '1' (do not change)
 *   ALMA_PORT       - Server listen port (default: 23001)
 *   ALMA_DATA_DIR   - Override user data directory
 *   ALMA_APP_PATH   - Override app path (for finding bundled resources)
 */

// Mark as headless BEFORE any other imports
process.env.ALMA_HEADLESS = '1';

const port = parseInt(process.env.ALMA_PORT || '23001', 10);

async function main() {
    try {
        const { APIServer } = await import('../server.js');
        const server = new APIServer(port);
        const actualPort = await server.start();
        console.log(`[alma-server] Ready on http://localhost:${actualPort}`);

        // Notify TUI with the ACTUAL port (may differ from requested if port was in use)
        if (process.send) {
            process.send({ type: 'server-ready', port: actualPort });
        }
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

    const shutdown = () => {
        console.log('\n[alma-server] Shutting down...');
        process.exit(0);
    };
    process.on('SIGINT', shutdown);
    process.on('SIGTERM', shutdown);
}

main();
