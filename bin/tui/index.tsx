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
import { withSynchronizedOutput } from './utils/synchronized-output.js';
import chalk from 'chalk';

// Injected at build time by esbuild (scripts/build-tui.ts)
declare const __APP_VERSION__: string;
declare const __ICON_BASE64__: string;
const appVersion = typeof __APP_VERSION__ !== 'undefined' ? __APP_VERSION__ : '0.0.0-dev';

/**
 * Spawn the headless server and wait for it to be ready.
 * Resolves once the server sends IPC with the actual port.
 */
async function startServer(): Promise<ChildProcess> {
    const __filename = fileURLToPath(import.meta.url);
    const __dirname = path.dirname(__filename);
    const serverPath = path.join(__dirname, 'server.mjs');

    if (!existsSync(serverPath)) {
        throw new Error(`server.mjs not found at ${serverPath}\n` + '  Run "pnpm build:server" first to build the headless server.');
    }

    return new Promise<ChildProcess>((resolve, reject) => {
        const child = fork(serverPath, [], {
            execPath: 'node',
            stdio: ['ignore', 'ignore', 'pipe', 'ipc'],
            env: { ...process.env, ALMA_HEADLESS: '1' },
        });

        const timeout = setTimeout(() => {
            child.kill();
            reject(new Error('Server startup timed out after 15s'));
        }, 15_000);

        child.on('message', (msg: { type?: string; port?: number }) => {
            if (msg?.type === 'server-ready' && msg.port) {
                clearTimeout(timeout);
                process.env.ALMA_API_URL = `http://localhost:${msg.port}`;
                resolve(child);
            }
        });

        child.on('error', err => {
            clearTimeout(timeout);
            reject(err);
        });

        child.on('exit', code => {
            clearTimeout(timeout);
            if (code !== null && code !== 0) {
                reject(new Error(`Server exited with code ${code}`));
            }
        });

        // Capture stderr for error reporting on crash
        let stderrBuf = '';
        child.stderr?.on('data', (data: Buffer) => {
            stderrBuf += data.toString();
        });
        child.on('exit', code => {
            if (code !== null && code !== 0 && stderrBuf) {
                process.stderr.write(chalk.red(stderrBuf));
            }
        });
    });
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
        // No backend found — start headless server and wait until it's listening
        process.stderr.write(chalk.dim('  Starting server...\n'));
        try {
            serverChild = await startServer();
            process.stderr.write(chalk.green('✓') + chalk.dim(` Server ready at ${process.env.ALMA_API_URL}\n`));
        } catch (err: unknown) {
            const message = err instanceof Error ? err.message : String(err);
            console.error(chalk.red('x') + chalk.dim(` Failed to start server: ${message}`));
            process.exit(1);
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

    // Load icon for Kitty graphics if supported.
    // Icon is embedded as base64 at build time; fall back to reading from disk in dev.
    let iconData: Buffer | null = null;
    if (supportsKittyGraphics()) {
        if (typeof __ICON_BASE64__ !== 'undefined' && __ICON_BASE64__) {
            iconData = Buffer.from(__ICON_BASE64__, 'base64');
        } else {
            // Dev mode: read from disk
            const __filename = fileURLToPath(import.meta.url);
            const __dirname = path.dirname(__filename);
            const iconRelPath = path.join('public', 'AppIcons', 'Assets.xcassets', 'AppIcon.appiconset', '128-mac.png');
            for (const base of ['../..', '..']) {
                try {
                    iconData = readFileSync(path.join(__dirname, base, iconRelPath));
                    break;
                } catch {
                    // try next candidate
                }
            }
        }
    }

    // Clear screen
    process.stdout.write('\x1b[2J\x1b[H');

    // Ink repaints the whole screen once the UI is taller than the terminal;
    // synchronized output keeps that clear + redraw from flashing (worst over SSH).
    const { waitUntilExit } = render(React.createElement(App, { version: appVersion, iconData }), {
        exitOnCtrlC: false,
        stdout: process.stdout.isTTY ? withSynchronizedOutput(process.stdout) : process.stdout,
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
