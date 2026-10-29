// An agent's folder, read-only from the phone: the pane's working directory
// as herdr reports it, never a path the phone names. Links are followed
// before the check, so one pointing out of the folder leads nowhere.

import fs from 'fs';
import path from 'path';

/**
 * The real path of `rel` inside `root`, or null when it is not there or
 * lies outside it (`..`, an absolute path, a link that leads out).
 */
export function paneFilePath(root: string, rel: string): string | null {
    let realRoot: string;
    let real: string;
    try {
        realRoot = fs.realpathSync(root);
        real = fs.realpathSync(path.resolve(realRoot, rel.replace(/^\/+/, '')));
    } catch {
        return null;
    }
    if (real === realRoot) return real;
    return real.startsWith(realRoot.endsWith(path.sep) ? realRoot : realRoot + path.sep) ? real : null;
}
