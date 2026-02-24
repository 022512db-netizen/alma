/**
 * Helper module for managing Python and uv for local TTS setup.
 *
 * Provides functions to resolve bundled/system uv, auto-download Python via uv,
 * and create virtual environments with fast dependency installation.
 */

import * as fs from 'fs';
import * as path from 'path';
import { execSync } from 'child_process';
import { app } from 'electron';

/**
 * Resolve the path to the uv binary.
 * Search order: bundled (packaged app) → dev vendor → system PATH
 */
export function resolveUvPath(): string | null {
    const isWin = process.platform === 'win32';
    const uvFilename = isWin ? 'uv.exe' : 'uv';

    // 1. Bundled in packaged app (process.resourcesPath/uv/uv)
    if (process.resourcesPath) {
        const bundledPath = path.join(process.resourcesPath, 'uv', uvFilename);
        if (fs.existsSync(bundledPath)) {
            return bundledPath;
        }
    }

    // 2. Dev mode: vendor directory
    const platformArch = `${process.platform}-${process.arch}`;
    const devPaths = [
        path.join(app.getAppPath(), 'vendor', 'uv', platformArch, uvFilename),
        path.join(app.getAppPath(), '..', 'vendor', 'uv', platformArch, uvFilename),
    ];
    for (const devPath of devPaths) {
        if (fs.existsSync(devPath)) {
            return devPath;
        }
    }

    // 3. System PATH
    try {
        const cmd = isWin ? 'where uv' : 'which uv';
        const result = execSync(cmd, { encoding: 'utf-8', timeout: 5000 }).trim();
        if (result && fs.existsSync(result.split('\n')[0])) {
            return result.split('\n')[0];
        }
    } catch {
        // not in PATH
    }

    return null;
}

/**
 * Resolve the best available Python binary.
 * Search order: venv python → uv-managed python → system python3
 */
export function resolvePythonPath(ttsDir: string): string | null {
    const isWin = process.platform === 'win32';
    const pythonBin = isWin ? 'python.exe' : 'python3';
    const binDir = isWin ? 'Scripts' : 'bin';

    // 1. Existing venv
    const venvPython = path.join(ttsDir, '.venv', binDir, pythonBin);
    if (fs.existsSync(venvPython)) {
        return venvPython;
    }

    // 2. uv-managed Python in ttsDir/python/
    const pythonDir = path.join(ttsDir, 'python');
    if (fs.existsSync(pythonDir)) {
        try {
            // Look for cpython-3.12.*/bin/python3 or similar
            for (const entry of fs.readdirSync(pythonDir)) {
                const candidateBin = path.join(pythonDir, entry, binDir, pythonBin);
                if (fs.existsSync(candidateBin)) {
                    return candidateBin;
                }
                // uv may nest under lib/ or install/
                const candidateBin2 = path.join(pythonDir, entry, 'install', binDir, pythonBin);
                if (fs.existsSync(candidateBin2)) {
                    return candidateBin2;
                }
            }
        } catch {
            // ignore
        }
    }

    // 3. System python3 (must be >= 3.10 for mlx-audio)
    try {
        const cmd = isWin ? 'where python' : 'which python3';
        const result = execSync(cmd, { encoding: 'utf-8', timeout: 5000 }).trim();
        if (result) {
            const pythonExe = result.split('\n')[0];
            const versionOutput = execSync(`"${pythonExe}" --version`, { timeout: 5000, encoding: 'utf-8' }).trim();
            // Parse version: "Python 3.x.y" → check major.minor >= 3.10
            const match = versionOutput.match(/Python\s+(\d+)\.(\d+)/);
            if (match) {
                const major = parseInt(match[1], 10);
                const minor = parseInt(match[2], 10);
                if (major >= 3 && minor >= 10) {
                    return pythonExe;
                }
                // Python too old (e.g. 3.9), skip — will trigger uv download
            }
        }
    } catch {
        // not found
    }

    return null;
}

/**
 * Check if system python3 is available.
 */
export function hasSystemPython(): boolean {
    try {
        execSync('python3 --version', { timeout: 5000, encoding: 'utf-8' });
        return true;
    } catch {
        return false;
    }
}

/**
 * Ensure Python is available, downloading via uv if needed.
 * Returns the path to a usable Python binary.
 */
export async function ensurePython(ttsDir: string, onProgress: (msg: string) => void, proxyEnv: NodeJS.ProcessEnv): Promise<string> {
    // Check for existing python (venv or system)
    const existingPython = resolvePythonPath(ttsDir);
    if (existingPython) {
        return existingPython;
    }

    // No Python found — try to install via uv
    const uvPath = resolveUvPath();
    if (!uvPath) {
        throw new Error('Python 3 not found and uv is not available to install it. Install Python manually: brew install python3');
    }

    onProgress('Downloading Python runtime via uv...');

    const pythonInstallDir = path.join(ttsDir, 'python');
    fs.mkdirSync(pythonInstallDir, { recursive: true });

    execSync(`"${uvPath}" python install 3.12 --python-preference only-managed --install-dir "${pythonInstallDir}"`, {
        timeout: 300000, // 5 minutes
        encoding: 'utf-8',
        env: proxyEnv,
    });

    onProgress('Python runtime installed.');

    // Find the newly installed python
    const newPython = resolvePythonPath(ttsDir);
    if (!newPython) {
        throw new Error('Failed to locate Python after uv installation.');
    }

    return newPython;
}

/**
 * Check whether dependencies were fully installed in the venv.
 * A marker file (.deps-installed) is written after successful pip install.
 */
export function hasVenvDeps(ttsDir: string): boolean {
    const venvPath = path.join(ttsDir, '.venv');
    return fs.existsSync(path.join(venvPath, '.deps-installed'));
}

/**
 * Create venv and install dependencies.
 * Uses uv for fast installation when available, falls back to pip.
 * Returns the path to the venv Python binary.
 *
 * Uses a marker file (.deps-installed) to track whether dependencies were
 * successfully installed. If the venv exists but the marker is missing
 * (e.g. previous install was interrupted), deps will be re-installed.
 */
export async function ensureVenv(ttsDir: string, pythonPath: string, onProgress: (msg: string) => void, proxyEnv: NodeJS.ProcessEnv): Promise<string> {
    const isWin = process.platform === 'win32';
    const binDir = isWin ? 'Scripts' : 'bin';
    const pythonBin = isWin ? 'python.exe' : 'python3';
    const venvPath = path.join(ttsDir, '.venv');
    const venvPython = path.join(venvPath, binDir, pythonBin);
    const requirementsPath = path.join(ttsDir, 'requirements.txt');
    const depsMarker = path.join(venvPath, '.deps-installed');

    const venvExists = fs.existsSync(venvPython);
    const depsInstalled = fs.existsSync(depsMarker);

    if (venvExists && depsInstalled) {
        onProgress('Virtual environment already exists.');
        return venvPython;
    }

    const uvPath = resolveUvPath();

    if (uvPath) {
        if (!venvExists) {
            // Create the venv only if it doesn't exist yet
            onProgress('Creating Python virtual environment (uv)...');
            execSync(`"${uvPath}" venv --python "${pythonPath}" "${venvPath}"`, {
                timeout: 60000,
                encoding: 'utf-8',
                env: proxyEnv,
            });
        }

        onProgress('Installing dependencies with uv (this is fast)...');
        execSync(`"${uvPath}" pip install -r "${requirementsPath}" --python "${venvPython}"`, {
            timeout: 600000,
            encoding: 'utf-8',
            env: proxyEnv,
        });
    } else {
        if (!venvExists) {
            // Fallback to standard python3 -m venv + pip
            onProgress('Creating Python virtual environment...');
            execSync(`"${pythonPath}" -m venv "${venvPath}"`, { timeout: 60000 });
        }

        onProgress('Installing dependencies (this may take a few minutes)...');
        const pipPath = path.join(venvPath, binDir, isWin ? 'pip.exe' : 'pip');
        execSync(`"${pipPath}" install -r "${requirementsPath}"`, {
            timeout: 600000,
            encoding: 'utf-8',
            env: proxyEnv,
        });
    }

    // Mark deps as successfully installed
    fs.writeFileSync(depsMarker, new Date().toISOString(), 'utf-8');

    return venvPython;
}
