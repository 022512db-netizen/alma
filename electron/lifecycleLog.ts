import { app } from './headless/electron-shim';
import fs from 'node:fs';
import path from 'node:path';

/**
 * userData/lifecycle.log: one line per launch, quit request and exit, so an
 * "Alma quit by itself" report can be attributed afterwards. Before this, an
 * orderly quit left no trace of who asked for it (menu, update install,
 * relaunch, crash recovery, a signal, the OS).
 *
 * Writes are synchronous on purpose: they happen a handful of times per
 * process lifetime, and the last ones run while the process is exiting, when
 * an async write would be lost. The file is capped, not rotated.
 */
const LIFECYCLE_LOG_MAX_BYTES = 1024 * 1024;

let quitReason: string | undefined;

function logPath(): string | undefined {
    try {
        return path.join(app.getPath('userData'), 'lifecycle.log');
    } catch {
        return undefined;
    }
}

export function appendLifecycle(event: string, detail?: Record<string, unknown>): void {
    const file = logPath();
    if (!file) return;
    const line = `${new Date().toISOString()} pid=${process.pid} v=${app.getVersion()} ${event}${detail ? ` ${JSON.stringify(detail)}` : ''}\n`;
    try {
        let size = 0;
        try {
            size = fs.statSync(file).size;
        } catch {
            // No log yet.
        }
        if (size + Buffer.byteLength(line) > LIFECYCLE_LOG_MAX_BYTES) return;
        fs.appendFileSync(file, line);
    } catch {
        // Logging must never break launch or quit.
    }
}

/** Records why the app is about to quit; the first reason of a quit wins. */
export function noteQuitReason(reason: string, detail?: Record<string, unknown>): void {
    if (!quitReason) quitReason = reason;
    appendLifecycle(`quit-requested reason=${reason}`, detail);
}

export function getQuitReason(): string {
    return quitReason ?? 'unattributed (Cmd+Q, Dock/tray quit, OS logout or shutdown)';
}

let installed = false;

/**
 * Wires launch/exit logging. No signal listeners: Electron installs its own
 * graceful SIGTERM/SIGINT handling, and a Node listener would replace it. A
 * signal-initiated quit shows up as an unattributed before-quit.
 */
export function installLifecycleLog(): void {
    if (installed) return;
    installed = true;
    appendLifecycle('launch', { platform: process.platform });
    app.on('before-quit', () => appendLifecycle(`before-quit reason=${getQuitReason()}`));
    app.on('will-quit', () => appendLifecycle('will-quit'));
    app.on('quit', (_event, exitCode) => appendLifecycle(`quit exitCode=${exitCode}`));
}
