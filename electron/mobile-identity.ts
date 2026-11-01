/**
 * How a phone paired with several Macs tells them apart.
 *
 * Every relay pairing shares the relay's host, so the phone needs a name to
 * show (`macDisplayName`, served by /api/health) and a key to match a push
 * notification to the pairing it came from (`mobilePairingKey`). The key is
 * a hash of the connect code, never the code itself: notifications travel
 * through Apple.
 *
 * The name is the user's "Device name" setting (Settings → Remote Access)
 * when set, and the machine's own name otherwise.
 */

import crypto from 'crypto';
import { execFileSync } from 'child_process';
import os from 'os';

export function mobilePairingKey(connectCode: string | null | undefined): string | null {
    const code = connectCode?.trim();
    if (!code) return null;
    return crypto.createHash('sha256').update(code).digest('hex').slice(0, 16);
}

/** Longest name we advertise; a pasted paragraph would break every list it appears in. */
export const MAX_DEVICE_NAME_LENGTH = 60;

/** The custom name if it has any visible characters, else the automatic one. */
export function resolveDeviceName(custom: unknown, auto: string): string {
    if (typeof custom !== 'string') return auto;
    const trimmed = custom.replace(/\s+/g, ' ').trim().slice(0, MAX_DEVICE_NAME_LENGTH).trim();
    return trimmed || auto;
}

let cachedAutoName: string | null = null;
let customName: string | null = null;

/** "yetone's MacBook Pro" rather than "Yetones-MacBook-Pro.local". */
export function autoDeviceName(): string {
    if (cachedAutoName) return cachedAutoName;
    let name = '';
    if (process.platform === 'darwin') {
        try {
            name = execFileSync('/usr/sbin/scutil', ['--get', 'ComputerName'], { encoding: 'utf8', timeout: 1000 }).trim();
        } catch {
            // No ComputerName set; the host name below still names this Mac.
        }
    }
    cachedAutoName = name || os.hostname().replace(/\.(local|lan)$/i, '');
    return cachedAutoName;
}

/**
 * Apply the "Device name" setting. Empty or missing clears it, so the name
 * falls back to the automatic one. Also forgets the cached automatic name,
 * which picks up a ComputerName changed since launch.
 */
export function setCustomDeviceName(name: unknown): void {
    customName = resolveDeviceName(name, '') || null;
    cachedAutoName = null;
}

/** The name phones and other devices see for this computer. */
export function macDisplayName(): string {
    return customName ?? autoDeviceName();
}
