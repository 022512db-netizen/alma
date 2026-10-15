/**
 * Custom launcher icon for an AppImage install (Linux).
 *
 * `win.setIcon` only changes the running window. App launchers (walker,
 * rofi, GNOME/KDE menus) read the `Icon=` of the `.desktop` entry the user or
 * an integration tool (Gear Lever, AppImageLauncher, a hand-written entry)
 * created for the AppImage, so the Settings → App icon choice is also written
 * into the user's own entries that launch this AppImage. The previous value
 * is kept in `X-Alma-Original-Icon` so choosing the default icon restores it.
 *
 * The icon file is copied to userData: an AppImage's resources live under a
 * temporary `/tmp/.mount_*` that disappears when Alma quits. Only entries in
 * the user's data dir are touched; a deb/rpm install owns its system entry.
 */

import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';

export const ORIGINAL_ICON_KEY = 'X-Alma-Original-Icon';

export function getUserApplicationsDir(env: NodeJS.ProcessEnv = process.env): string {
    const dataHome = env.XDG_DATA_HOME?.trim() || path.join(os.homedir(), '.local', 'share');
    return path.join(dataHome, 'applications');
}

/** Line range [start, end) of the `[Desktop Entry]` group's keys, or null. */
function desktopEntryRange(lines: string[]): [number, number] | null {
    const start = lines.findIndex(line => line.trim() === '[Desktop Entry]');
    if (start === -1) return null;
    let end = start + 1;
    while (end < lines.length && !/^\s*\[.*\]\s*$/.test(lines[end])) end++;
    return [start + 1, end];
}

function isKey(line: string, key: string): boolean {
    return line.trimStart().startsWith(`${key}=`);
}

function valueOf(line: string): string {
    return line.slice(line.indexOf('=') + 1).trim();
}

/** Whether the entry's `Exec=` runs the AppImage at one of `appImagePaths`. */
export function desktopEntryLaunches(content: string, appImagePaths: string[]): boolean {
    const lines = content.split('\n');
    const range = desktopEntryRange(lines);
    const exec = range && lines.slice(...range).find(line => isKey(line, 'Exec'));
    if (!exec) return false;
    const command = valueOf(exec);
    return appImagePaths.some(appImagePath => {
        const at = command.indexOf(appImagePath);
        if (at === -1) return false;
        // `/opt/Alma.AppImage` must not match `/opt/Alma.AppImage.bak`.
        const next = command[at + appImagePath.length];
        return next === undefined || next === ' ' || next === '"' || next === "'";
    });
}

/**
 * Point the entry's icon at `icon`, or restore the icon it had before Alma
 * changed it when `icon` is null. Returns null when nothing changes.
 */
export function rewriteDesktopIcon(content: string, icon: string | null): string | null {
    const lines = content.split('\n');
    const range = desktopEntryRange(lines);
    if (!range) return null;
    const group = lines.slice(...range);
    const iconLine = group.find(line => isKey(line, 'Icon'));
    const originalLine = group.find(line => isKey(line, ORIGINAL_ICON_KEY));

    let next: string[];
    if (icon === null) {
        if (originalLine === undefined) return null;
        const original = valueOf(originalLine);
        next = group.filter(line => line !== originalLine && (original || line !== iconLine));
        if (original) next = iconLine === undefined ? append(next, `Icon=${original}`) : next.map(line => (line === iconLine ? `Icon=${original}` : line));
    } else {
        if (originalLine !== undefined && iconLine !== undefined && valueOf(iconLine) === icon) return null;
        // Recorded once, so re-applying never stores Alma's own copy as the original.
        next = originalLine === undefined ? append(group, `${ORIGINAL_ICON_KEY}=${iconLine === undefined ? '' : valueOf(iconLine)}`) : group;
        next = iconLine === undefined ? append(next, `Icon=${icon}`) : next.map(line => (line === iconLine ? `Icon=${icon}` : line));
    }
    lines.splice(range[0], range[1] - range[0], ...next);
    return lines.join('\n');
}

/** Add a key after the group's last non-blank line, keeping the blank separator. */
function append(group: string[], line: string): string[] {
    let at = group.length;
    while (at > 0 && group[at - 1].trim() === '') at--;
    return [...group.slice(0, at), line, ...group.slice(at)];
}

export interface SyncLinuxDesktopIconOptions {
    appImagePath: string;
    /** PNG of the chosen icon, or null for the default icon. */
    iconPath: string | null;
    userDataDir: string;
    applicationsDir?: string;
}

/** Returns how many `.desktop` entries were rewritten. */
export async function syncLinuxDesktopIcon(options: SyncLinuxDesktopIconOptions): Promise<number> {
    const applicationsDir = options.applicationsDir ?? getUserApplicationsDir();
    let names: string[];
    try {
        names = (await fs.promises.readdir(applicationsDir)).filter(name => name.endsWith('.desktop'));
    } catch {
        return 0;
    }
    const appImagePaths = [options.appImagePath];
    try {
        const real = await fs.promises.realpath(options.appImagePath);
        if (real !== options.appImagePath) appImagePaths.push(real);
    } catch {
        // Keep the path as given.
    }

    let icon: string | null = null;
    if (options.iconPath) {
        const iconDir = path.join(options.userDataDir, 'app-icon');
        icon = path.join(iconDir, path.basename(options.iconPath));
        await fs.promises.mkdir(iconDir, { recursive: true });
        await fs.promises.copyFile(options.iconPath, icon);
    }

    let changed = 0;
    for (const name of names) {
        const file = path.join(applicationsDir, name);
        try {
            const content = await fs.promises.readFile(file, 'utf8');
            if (!desktopEntryLaunches(content, appImagePaths)) continue;
            const next = rewriteDesktopIcon(content, icon);
            if (next === null) continue;
            await fs.promises.writeFile(file, next);
            changed++;
        } catch (error) {
            console.warn('[AppIcon] Could not update desktop entry:', file, error);
        }
    }
    return changed;
}
