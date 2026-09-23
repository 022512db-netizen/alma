/**
 * Custom Finder/Launchpad icon for Alma's own .app bundle (macOS).
 *
 * `app.dock.setIcon` only changes the running Dock tile. Launchpad, Finder,
 * Spotlight and the Dock tile of a quit app read the bundle's icon, so the
 * Settings → App icon choice is also written onto the bundle with
 * NSWorkspace.setIcon:forFile:options: (the Finder "Get Info → paste icon"
 * mechanism: an `Icon\r` file plus a FinderInfo flag at the bundle root).
 * That leaves the signature valid for Gatekeeper (`spctl -a` still accepts
 * it); clearing the icon removes both again.
 *
 * An update replaces the whole bundle, so startup re-applies a non-default
 * choice. Runs through osascript/JXA (spawned by Alma, so macOS treats it as
 * the app changing itself) and never shows UI.
 */

import { execFile } from 'child_process';
import * as fs from 'fs';
import * as path from 'path';

const LSREGISTER = '/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister';

// argv[0] = bundle path, argv[1] = .icns path or '' to restore the bundle's own icon.
const SET_ICON_JXA = `
ObjC.import('AppKit');
function run(argv) {
    var img = argv[1] ? $.NSImage.alloc.initWithContentsOfFile(argv[1]) : $();
    if (argv[1] && (!img || img.isNil())) return 'no-image';
    return $.NSWorkspace.sharedWorkspace.setIconForFileOptions(img, argv[0], 0) ? 'ok' : 'failed';
}
`;

/** The .app bundle this process runs from, or null outside a packaged macOS app. */
export function getOwnBundlePath(execPath: string = process.execPath): string | null {
    // <X>.app/Contents/MacOS/<binary>
    const bundle = path.resolve(execPath, '..', '..', '..');
    return bundle.endsWith('.app') ? bundle : null;
}

export function bundleHasCustomIcon(bundlePath: string): boolean {
    return fs.existsSync(path.join(bundlePath, 'Icon\r'));
}

function runJxa(args: string[]): Promise<string> {
    return new Promise(resolve => {
        execFile('/usr/bin/osascript', ['-l', 'JavaScript', '-e', SET_ICON_JXA, ...args], { timeout: 15_000 }, (error, stdout) => {
            resolve(error ? `error: ${error.message}` : stdout.trim());
        });
    });
}

/**
 * Put `icnsPath` on the bundle, or restore the bundle's own icon when it is
 * null. Returns false (and changes nothing) when the bundle is not writable.
 */
export async function setBundleIcon(bundlePath: string, icnsPath: string | null): Promise<boolean> {
    if (process.platform !== 'darwin') return false;
    if (!icnsPath && !bundleHasCustomIcon(bundlePath)) return true;
    try {
        fs.accessSync(bundlePath, fs.constants.W_OK);
    } catch {
        // Installed by another user / read-only volume: the Dock tile still changes.
        console.warn('[AppIcon] App bundle is not writable, skipping Launchpad icon:', bundlePath);
        return false;
    }
    const result = await runJxa([bundlePath, icnsPath ?? '']);
    if (result !== 'ok') {
        console.warn('[AppIcon] Could not set bundle icon:', result);
        return false;
    }
    // Launchpad caches icons per bundle; re-registering makes it pick up the change.
    execFile(LSREGISTER, ['-f', bundlePath], { timeout: 15_000 }, error => {
        if (error) console.warn('[AppIcon] lsregister failed:', error.message);
    });
    return true;
}
