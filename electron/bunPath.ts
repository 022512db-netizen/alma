import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { app } from './headless/electron-shim';

/**
 * Why Bun cannot run on this machine, or null when it can.
 *
 * Every Bun release since 1.1.21 is built for macOS 13 or later, and Alma
 * also runs on macOS 12 (Darwin 21): there the bundled binary would fail to
 * launch, so callers report this instead.
 */
export function bunUnsupportedReason(): string | null {
    if (process.platform !== 'darwin') return null;
    const darwinMajor = Number.parseInt(os.release().split('.')[0] ?? '', 10);
    if (Number.isFinite(darwinMajor) && darwinMajor < 22) {
        return 'This feature needs macOS 13 or later: the Bun runtime it uses does not run on macOS 12.';
    }
    return null;
}

/**
 * Resolve the path to the bundled Bun binary.
 * Search order: bundled (packaged app) → dev vendor → null.
 * Null as well where Bun does not run (see bunUnsupportedReason).
 */
export function resolveBunPath(): string | null {
    if (bunUnsupportedReason()) return null;
    const isWin = process.platform === 'win32';
    const bunFilename = isWin ? 'bun.exe' : 'bun';

    // Contract tests only (server-go/scripts/contract.sh): a fake bun the
    // test puts in its sandbox, or none.
    const testPath = process.env.ALMA_TEST_BUN_PATH;
    if (testPath) return fs.existsSync(testPath) ? testPath : null;

    // 1. Bundled in packaged app (process.resourcesPath/bun/bun)
    if (process.resourcesPath) {
        const bundledPath = path.join(process.resourcesPath, 'bun', bunFilename);
        if (fs.existsSync(bundledPath)) {
            return bundledPath;
        }
    }

    // 2. Dev mode: vendor directory
    const platformArch = `${process.platform}-${process.arch}`;
    const devPaths = [
        path.join(app.getAppPath(), 'vendor', 'bun', platformArch, bunFilename),
        path.join(app.getAppPath(), '..', 'vendor', 'bun', platformArch, bunFilename),
    ];
    for (const devPath of devPaths) {
        if (fs.existsSync(devPath)) {
            return devPath;
        }
    }

    return null;
}
