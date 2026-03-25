#!/usr/bin/env node
/**
 * Alma TUI Entry Point
 *
 * A beautiful terminal interface for Alma AI assistant.
 *
 * Auto-detects whether an Alma backend (desktop app or standalone server) is
 * already running. If reachable, connects directly. If not, automatically
 * starts a headless server (requires bin/server.mjs from `pnpm build:server`).
 *
 * Flags:
 *   --no-serve   Disable auto-start; fail if no backend is running.
 */
import React from 'react';
import { render } from 'ink';
import { fork, type ChildProcess } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import { App } from './App.js';
import { api } from './api/client.js';
import { supportsKittyGraphics } from './utils/kitty-graphics.js';
import chalk from 'chalk';

// Injected at build time by esbuild (scripts/build-tui.ts)
declare const __APP_VERSION__: string;
const appVersion = typeof __APP_VERSION__ !== 'undefined' ? __APP_VERSION__ : '0.0.0-dev';

/**
 * Spawn the headless server as a background child process.
 * Does NOT block — the TUI renders immediately while the server boots.
 * The TUI's WebSocket reconnect logic will connect once the server is ready.
 */
function startServerProcess(): ChildProcess {
    const __filename = fileURLToPath(import.meta.url);
    const __dirname = path.dirname(__filename);
    const serverPath = path.join(__dirname, 'server.mjs');

    if (!existsSync(serverPath)) {
        throw new Error(`server.mjs not found at ${serverPath}\n` + '  Run "pnpm build:server" first to build the headless server.');
    }

    // Server requires Node.js (better-sqlite3 doesn't support Bun),
    // so always fork with 'node' regardless of current runtime.
    const child = fork(serverPath, [], {
        execPath: 'node',
        stdio: ['ignore', 'ignore', 'pipe', 'ipc'],
        env: { ...process.env, ALMA_HEADLESS: '1' },
    });

    // If server sends its port, update the API URL for the TUI
    child.on('message', (msg: { type?: string; port?: number }) => {
        if (msg?.type === 'server-ready' && msg.port) {
            process.env.ALMA_API_URL = `http://localhost:${msg.port}`;
        }
    });

    // Log fatal errors to stderr (only on crash)
    let stderrBuf = '';
    child.stderr?.on('data', (data: Buffer) => {
        stderrBuf += data.toString();
    });
    child.on('exit', code => {
        if (code !== null && code !== 0 && stderrBuf) {
            process.stderr.write(chalk.red(stderrBuf));
        }
    });

    return child;
}

async function main() {
    // Check TTY
    if (!process.stdin.isTTY) {
        console.error(chalk.red('x') + chalk.dim(' Alma TUI requires an interactive terminal.'));
        console.error(chalk.dim('  Use ') + chalk.cyan('alma run') + chalk.dim(' for non-interactive mode.'));
        process.exit(1);
    }

    const noServe = process.argv.includes('--no-serve');
    let serverChild: ChildProcess | null = null;

    // Auto-detect: try connecting to an existing backend first
    const backendAvailable = await api.ping();

    if (!backendAvailable && !noServe) {
        // No backend found — start headless server in background (don't block TUI)
        try {
            serverChild = startServerProcess();
        } catch (err: unknown) {
            // Non-fatal: TUI will show "connecting..." state and retry
            const message = err instanceof Error ? err.message : String(err);
            process.stderr.write(chalk.red('x') + chalk.dim(` Failed to start server: ${message}\n`));
        }
    } else if (!backendAvailable && noServe) {
        // User explicitly disabled auto-start
        console.error(chalk.red('x') + chalk.dim(' Cannot connect to Alma at ') + chalk.yellow(api.getBaseUrl()));
        console.error(chalk.dim('  No backend running and --no-serve was specified.'));
        process.exit(1);
    }

    // Clean up server on exit (only if we started it)
    const cleanup = () => {
        if (serverChild && !serverChild.killed) {
            serverChild.kill('SIGTERM');
        }
    };
    process.on('exit', cleanup);
    process.on('SIGINT', cleanup);
    process.on('SIGTERM', cleanup);

    // Load icon for Kitty graphics if supported
    let iconData: Buffer | null = null;
    if (supportsKittyGraphics()) {
        const __filename = fileURLToPath(import.meta.url);
        const __dirname = path.dirname(__filename);
        const iconRelPath = path.join('public', 'AppIcons', 'Assets.xcassets', 'AppIcon.appiconset', '128-mac.png');
        // Try multiple base paths: source (bin/tui/) vs built (bin/)
        const candidates = [
            path.join(__dirname, '..', '..', iconRelPath), // from bin/tui/
            path.join(__dirname, '..', iconRelPath), // from bin/
        ];
        for (const p of candidates) {
            try {
                iconData = readFileSync(p);
                break;
            } catch {
                // try next candidate
            }
        }
    }

    // Clear screen
    process.stdout.write('\x1b[2J\x1b[H');

    const { waitUntilExit } = render(React.createElement(App, { version: appVersion, iconData }), {
        exitOnCtrlC: false,
    });

    await waitUntilExit();

    // Clean exit
    cleanup();
    process.stdout.write('\x1b[2J\x1b[H');
    console.log(chalk.dim('\n  Goodbye from Alma\n'));
}

main().catch(err => {
    console.error(chalk.red('Fatal error:'), err.message);
    process.exit(1);
});
