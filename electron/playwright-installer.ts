import { existsSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { homedir } from 'node:os';
import { createRequire } from 'node:module';

const _require = createRequire(import.meta.url);

export type PlaywrightInstallStatus = {
    installed: boolean;
    installing: boolean;
    error?: string;
    progress?: string;
};

let installStatus: PlaywrightInstallStatus = {
    installed: false,
    installing: false,
};

const statusListeners: Set<(status: PlaywrightInstallStatus) => void> = new Set();

function notifyStatusChange() {
    for (const listener of statusListeners) {
        listener({ ...installStatus });
    }
}

export function onInstallStatusChange(listener: (status: PlaywrightInstallStatus) => void): () => void {
    statusListeners.add(listener);
    return () => statusListeners.delete(listener);
}

export function getInstallStatus(): PlaywrightInstallStatus {
    return { ...installStatus };
}

function getPlaywrightBrowserPath(): string {
    // Playwright stores browsers in platform-specific cache directories:
    // - macOS: ~/Library/Caches/ms-playwright
    // - Windows: %LOCALAPPDATA%/ms-playwright (usually ~/AppData/Local/ms-playwright)
    // - Linux: ~/.cache/ms-playwright
    if (process.platform === 'darwin') {
        return join(homedir(), 'Library', 'Caches', 'ms-playwright');
    }
    if (process.platform === 'win32') {
        return join(homedir(), 'AppData', 'Local', 'ms-playwright');
    }
    return join(homedir(), '.cache', 'ms-playwright');
}

export function isChromiumInstalled(): boolean {
    const browsersPath = getPlaywrightBrowserPath();
    if (!existsSync(browsersPath)) {
        return false;
    }

    // Check for chromium-headless-shell or chromium directory
    // Playwright uses versioned directories like chromium-1200 or chromium_headless_shell-1200
    try {
        const dirs = readdirSync(browsersPath);
        const hasChromium = dirs.some((dir: string) => dir.startsWith('chromium-') || dir.startsWith('chromium_headless_shell-'));
        return hasChromium;
    } catch {
        return false;
    }
}

async function installWithPlaywrightCLI(): Promise<void> {
    // Use Playwright's built-in browser installer CLI
    // This uses the bundled playwright-core and Electron's Node.js runtime
    const playwrightCorePath = _require.resolve('playwright-core/package.json');
    const playwrightCoreDir = join(playwrightCorePath, '..');
    const cliPath = join(playwrightCoreDir, 'cli.js');

    return new Promise((resolve, reject) => {
        const { fork } = _require('node:child_process');

        console.log('Installing Playwright Chromium browser...');

        const child = fork(cliPath, ['install', 'chromium'], {
            stdio: ['ignore', 'pipe', 'pipe', 'ipc'],
            env: {
                ...process.env,
                PLAYWRIGHT_BROWSERS_PATH: undefined,
            },
        });

        let output = '';

        child.stdout?.on('data', (data: Buffer) => {
            const text = data.toString().trim();
            output += text + '\n';
            if (text) {
                console.log('Playwright:', text);
                installStatus = {
                    ...installStatus,
                    progress: text,
                };
                notifyStatusChange();
            }
        });

        child.stderr?.on('data', (data: Buffer) => {
            const text = data.toString().trim();
            output += text + '\n';
            if (text && !text.toLowerCase().includes('error')) {
                console.log('Playwright:', text);
                installStatus = {
                    ...installStatus,
                    progress: text,
                };
                notifyStatusChange();
            }
        });

        child.on('close', (code: number | null) => {
            if (code === 0) {
                console.log('Playwright Chromium browser installed successfully');
                resolve();
            } else {
                reject(new Error(`Installation failed (exit code: ${code})\n${output}`));
            }
        });

        child.on('error', (err: Error) => {
            reject(new Error(`Failed to start installer: ${err.message}`));
        });
    });
}

export async function ensurePlaywrightBrowsers(): Promise<void> {
    // Check if already installed
    if (isChromiumInstalled()) {
        installStatus = { installed: true, installing: false };
        notifyStatusChange();
        console.log('Playwright Chromium browser already installed');
        return;
    }

    // Check if already installing
    if (installStatus.installing) {
        console.log('Playwright browser installation already in progress');
        return;
    }

    installStatus = { installed: false, installing: true, progress: 'Starting installation...' };
    notifyStatusChange();

    try {
        await installWithPlaywrightCLI();
        installStatus = { installed: true, installing: false };
        notifyStatusChange();
    } catch (error) {
        const errorMsg = `Failed to install Playwright browser: ${error instanceof Error ? error.message : String(error)}`;
        console.error(errorMsg);
        installStatus = {
            installed: false,
            installing: false,
            error: errorMsg,
        };
        notifyStatusChange();
        throw new Error(errorMsg);
    }
}

export async function installPlaywrightBrowsersIfNeeded(): Promise<void> {
    try {
        await ensurePlaywrightBrowsers();
    } catch (error) {
        // Log error but don't crash the app
        console.error('Failed to install Playwright browsers:', error);
    }
}
