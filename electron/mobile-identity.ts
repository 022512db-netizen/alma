/**
 * How a phone paired with several Macs tells them apart.
 *
 * Every relay pairing shares the relay's host, so the phone needs a name to
 * show (`macDisplayName`, served by /api/health) and a key to match a push
 * notification to the pairing it came from (`mobilePairingKey`). The key is
 * a hash of the connect code, never the code itself: notifications travel
 * through Apple.
 */

import crypto from 'crypto';
import { execFileSync } from 'child_process';
import os from 'os';

export function mobilePairingKey(connectCode: string | null | undefined): string | null {
    const code = connectCode?.trim();
    if (!code) return null;
    return crypto.createHash('sha256').update(code).digest('hex').slice(0, 16);
}

let cachedName: string | null = null;

/** "yetone's MacBook Pro" rather than "Yetones-MacBook-Pro.local". */
export function macDisplayName(): string {
    if (cachedName) return cachedName;
    let name = '';
    if (process.platform === 'darwin') {
        try {
            name = execFileSync('/usr/sbin/scutil', ['--get', 'ComputerName'], { encoding: 'utf8', timeout: 1000 }).trim();
        } catch {
            // No ComputerName set; the host name below still names this Mac.
        }
    }
    cachedName = name || os.hostname().replace(/\.local$/i, '');
    return cachedName;
}
