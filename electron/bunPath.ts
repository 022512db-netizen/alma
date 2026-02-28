import * as fs from 'fs';
import * as path from 'path';
import { app } from 'electron';

/**
 * Resolve the path to the bundled Bun binary.
 * Search order: bundled (packaged app) → dev vendor → null
 */
export function resolveBunPath(): string | null {
    const isWin = process.platform === 'win32';
    const bunFilename = isWin ? 'bun.exe' : 'bun';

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
