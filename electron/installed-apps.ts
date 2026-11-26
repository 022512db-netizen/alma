/**
 * Installed applications on this computer, for picking one's icon as a
 * project icon. The list is names and paths only (fast); each icon is read
 * on demand, since reading all of them takes seconds on a full /Applications.
 *
 * macOS: .app bundles in /Applications, /System/Applications, their Utilities
 * folders and ~/Applications, named as Finder shows them (localized).
 * Windows: Start Menu shortcuts. Elsewhere, and in the headless server (no
 * desktop to pick from), the list is unsupported.
 */
import { app, nativeImage, shell } from './headless/electron-shim';
import { execFile } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

export interface InstalledApp {
    name: string;
    path: string;
}

/** Stored icons are this many pixels square: sharp at the 28pt project-card size on Retina. */
const ICON_PX = 64;
const LIST_TTL_MS = 60_000;

let listCache: { at: number; apps: InstalledApp[] } | null = null;
const iconCache = new Map<string, Buffer>();

export function installedAppsSupported(): boolean {
    return process.env.ALMA_HEADLESS !== '1' && (process.platform === 'darwin' || process.platform === 'win32');
}

function readDirSafe(dir: string): fs.Dirent[] {
    try {
        return fs.readdirSync(dir, { withFileTypes: true });
    } catch {
        // Missing folder (e.g. no ~/Applications) or no permission: nothing to list there.
        return [];
    }
}

/** Finder's display names (localized, e.g. 日历 for Calendar.app), in one mdls call. */
function macDisplayNames(paths: string[]): Promise<string[] | null> {
    return new Promise(resolve => {
        execFile('/usr/bin/mdls', ['-name', 'kMDItemDisplayName', '-raw', ...paths], { maxBuffer: 4 * 1024 * 1024, timeout: 10_000 }, (error, stdout) => {
            if (error) return resolve(null);
            const names = stdout.split('\0');
            resolve(names.length >= paths.length ? names.slice(0, paths.length) : null);
        });
    });
}

async function listMacApps(): Promise<InstalledApp[]> {
    const roots = [
        '/Applications',
        '/Applications/Utilities',
        '/System/Applications',
        '/System/Applications/Utilities',
        path.join(os.homedir(), 'Applications'),
    ];
    const seen = new Set<string>();
    const paths: string[] = [];
    for (const root of roots) {
        for (const entry of readDirSafe(root)) {
            if (!entry.name.endsWith('.app') || entry.name.startsWith('.')) continue;
            const full = path.join(root, entry.name);
            let real = full;
            try {
                real = fs.realpathSync(full);
            } catch {
                // Dangling symlink: the app is gone.
                continue;
            }
            if (seen.has(real)) continue;
            seen.add(real);
            paths.push(full);
        }
    }
    const names = await macDisplayNames(paths);
    return paths.map((p, i) => {
        const display = names?.[i]?.trim();
        const fallback = path.basename(p, '.app');
        return { name: display && display !== '(null)' ? display.replace(/\.app$/, '') : fallback, path: p };
    });
}

function listWindowsApps(): InstalledApp[] {
    const roots = [
        path.join(process.env.ProgramData || 'C:\\ProgramData', 'Microsoft', 'Windows', 'Start Menu', 'Programs'),
        path.join(process.env.APPDATA || path.join(os.homedir(), 'AppData', 'Roaming'), 'Microsoft', 'Windows', 'Start Menu', 'Programs'),
    ];
    const apps: InstalledApp[] = [];
    const seen = new Set<string>();
    const walk = (dir: string, depth: number) => {
        for (const entry of readDirSafe(dir)) {
            const full = path.join(dir, entry.name);
            if (entry.isDirectory()) {
                if (depth < 3) walk(full, depth + 1);
                continue;
            }
            if (!entry.name.toLowerCase().endsWith('.lnk')) continue;
            const name = entry.name.slice(0, -4);
            // Uninstallers and help links are Start Menu clutter, not apps.
            if (/uninstall|卸载|アンインストール|readme|help$/i.test(name)) continue;
            const key = name.toLowerCase();
            if (seen.has(key)) continue;
            seen.add(key);
            apps.push({ name, path: full });
        }
    };
    for (const root of roots) walk(root, 0);
    return apps;
}

export async function listInstalledApps(): Promise<InstalledApp[]> {
    if (!installedAppsSupported()) return [];
    if (listCache && Date.now() - listCache.at < LIST_TTL_MS) return listCache.apps;
    const apps = process.platform === 'darwin' ? await listMacApps() : listWindowsApps();
    apps.sort((a, b) => a.name.localeCompare(b.name));
    listCache = { at: Date.now(), apps };
    return apps;
}

/** Expands %VAR% references, which shortcut icon paths often use (%SystemRoot%\\...). */
function expandWindowsEnv(p: string): string {
    return p.replace(/%([^%]+)%/g, (whole, name: string) => process.env[name] ?? whole);
}

/**
 * The icon a Start Menu shortcut shows. getFileIcon on the .lnk itself returns the
 * generic "shortcut to a file" icon on many machines (Been: every app a blank page
 * with an arrow), so read the icon from what the shortcut points at: its explicit
 * icon file, else its target. Shortcuts without a readable target (MSI advertised,
 * Store apps) fall back to the .lnk.
 */
async function windowsShortcutIcon(lnkPath: string): Promise<Electron.NativeImage> {
    const candidates: string[] = [];
    try {
        const link = shell.readShortcutLink(lnkPath);
        if (link.icon) candidates.push(expandWindowsEnv(link.icon));
        if (link.target) candidates.push(expandWindowsEnv(link.target));
    } catch {
        // Not a readable shell link: only the .lnk's own icon is available.
    }
    for (const candidate of candidates) {
        if (!fs.existsSync(candidate)) continue;
        try {
            const image = await app.getFileIcon(candidate, { size: 'large' });
            if (!image.isEmpty()) return image;
        } catch {
            // Unreadable icon source: try the next candidate.
        }
    }
    return app.getFileIcon(lnkPath, { size: 'large' });
}

/**
 * The icon of a listed app as a PNG, ICON_PX square. Only paths from the list
 * are read, so this cannot be pointed at arbitrary files. Null when the path
 * is not a listed app or the icon cannot be read.
 */
export async function installedAppIcon(appPath: string): Promise<Buffer | null> {
    if (!installedAppsSupported()) return null;
    const cached = iconCache.get(appPath);
    if (cached) return cached;
    const apps = await listInstalledApps();
    if (!apps.some(a => a.path === appPath)) return null;
    let image: Electron.NativeImage;
    if (process.platform === 'darwin') {
        // QuickLook draws the real icon. app.getFileIcon returns a generic placeholder for most
        // bundles on current macOS, and its 'large' size crashes. Resolve symlinks first:
        // /Applications/Safari.app links into a cryptex and thumbnails as a document otherwise.
        const real = fs.realpathSync(appPath);
        image = await nativeImage.createThumbnailFromPath(real, { width: ICON_PX, height: ICON_PX });
    } else {
        image = await windowsShortcutIcon(appPath);
    }
    if (image.isEmpty()) return null;
    const png = image.resize({ width: ICON_PX, height: ICON_PX, quality: 'best' }).toPNG();
    iconCache.set(appPath, png);
    return png;
}
