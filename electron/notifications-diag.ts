/**
 * Tiny diagnostic logger shared between notifications-manager and the
 * native impl. Append-only sync writes to ALMA_TOAST_DIAG_FILE so we don't
 * have to ask the user to copy-paste console output. Console mirror kept
 * for terminal visibility.
 *
 * Lives in its own file to avoid a circular import between
 * notifications-manager.ts and notifications-native-mac.ts.
 */
import fs from 'node:fs';

const DIAG_LOG_FILE = process.env.ALMA_TOAST_DIAG_FILE;

export function diagLog(...parts: unknown[]): void {
    const ts = new Date().toISOString();
    const line = `[${ts}] ${parts.map(p => (typeof p === 'string' ? p : JSON.stringify(p))).join(' ')}\n`;
    try {
        if (DIAG_LOG_FILE) fs.appendFileSync(DIAG_LOG_FILE, line);
    } catch {
        /* ignore */
    }
    console.log(line.trimEnd());
}
