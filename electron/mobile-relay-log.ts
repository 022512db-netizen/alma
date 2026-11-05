import fs from 'fs';
import path from 'path';

/**
 * The relay link's story, kept in userData/logs/mobile-relay.log as well as
 * the console. A packaged app's console goes nowhere (a Linux AppImage sends
 * stdout to /dev/null), and "the phone can't reach my computer" is diagnosed
 * after the fact, from this file.
 */
const LOG_MAX_BYTES = 1024 * 1024;
let logDir: string | null = null;

export function setMobileRelayLogDir(dir: string | null): void {
    logDir = dir;
}

export function mobileRelayLogFile(): string | null {
    return logDir ? path.join(logDir, 'mobile-relay.log') : null;
}

export function relayLog(level: 'log' | 'warn' | 'error', ...parts: unknown[]): void {
    console[level]('[MobileRelay]', ...parts);
    const file = mobileRelayLogFile();
    if (!file) return;
    const line = parts.map(p => (p instanceof Error ? p.message : typeof p === 'string' ? p : JSON.stringify(p))).join(' ');
    try {
        fs.mkdirSync(path.dirname(file), { recursive: true });
        if ((fs.statSync(file, { throwIfNoEntry: false })?.size ?? 0) > LOG_MAX_BYTES) fs.renameSync(file, `${file}.1`);
        fs.appendFileSync(file, `${new Date().toISOString()} ${level === 'log' ? '' : level.toUpperCase() + ' '}${line}\n`);
    } catch {
        /* the console still has it */
    }
}
