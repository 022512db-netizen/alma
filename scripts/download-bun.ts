/**
 * Download Bun binaries for bundling with Electron app.
 * Run this script before building to ensure Bun binaries are available.
 */

import * as fs from 'fs';
import * as path from 'path';
import * as https from 'https';
import { downloadWithRetry, githubRequestOptions } from './github-asset';
import { execSync } from 'child_process';

const BUN_VERSION = '1.3.14';

interface BunBinary {
    platform: string;
    arch: string;
    url: string;
    filename: string;
    /**
     * 'baseline' for Linux and Windows x64: bun's default x64 build needs
     * AVX2 and dies with SIGILL on CPUs without it (Celeron, Atom, some VMs),
     * taking every alma CLI command with it (Discord: Taichi94).
     */
    variant?: 'baseline';
}

const BINARIES: BunBinary[] = [
    {
        platform: 'darwin',
        arch: 'arm64',
        url: `https://github.com/oven-sh/bun/releases/download/bun-v${BUN_VERSION}/bun-darwin-aarch64.zip`,
        filename: 'bun',
    },
    {
        platform: 'darwin',
        arch: 'x64',
        url: `https://github.com/oven-sh/bun/releases/download/bun-v${BUN_VERSION}/bun-darwin-x64.zip`,
        filename: 'bun',
    },
    {
        platform: 'linux',
        arch: 'x64',
        url: `https://github.com/oven-sh/bun/releases/download/bun-v${BUN_VERSION}/bun-linux-x64-baseline.zip`,
        variant: 'baseline',
        filename: 'bun',
    },
    {
        platform: 'linux',
        arch: 'arm64',
        url: `https://github.com/oven-sh/bun/releases/download/bun-v${BUN_VERSION}/bun-linux-aarch64.zip`,
        filename: 'bun',
    },
    {
        platform: 'win32',
        arch: 'x64',
        url: `https://github.com/oven-sh/bun/releases/download/bun-v${BUN_VERSION}/bun-windows-x64-baseline.zip`,
        variant: 'baseline',
        filename: 'bun.exe',
    },
];

const VENDOR_DIR = path.join(process.cwd(), 'vendor', 'bun');

async function downloadFile(url: string, dest: string): Promise<void> {
    return new Promise((resolve, reject) => {
        const file = fs.createWriteStream(dest);

        const request = (urlStr: string) => {
            https
                .get(urlStr, githubRequestOptions(urlStr), response => {
                    // Handle redirects
                    if (response.statusCode === 302 || response.statusCode === 301) {
                        const redirectUrl = response.headers.location;
                        if (redirectUrl) {
                            request(redirectUrl);
                            return;
                        }
                    }

                    if (response.statusCode !== 200) {
                        reject(new Error(`Failed to download: ${response.statusCode}`));
                        return;
                    }

                    response.pipe(file);
                    file.on('finish', () => {
                        file.close();
                        resolve();
                    });
                })
                .on('error', err => {
                    // Partial file may never exist — a bare unlink throws ENOENT and masks the real error.
                    try {
                        fs.unlinkSync(dest);
                    } catch {
                        /* nothing to clean up */
                    }
                    reject(err);
                });
        };

        request(url);
    });
}

async function downloadFileWithRetry(url: string, dest: string): Promise<void> {
    await downloadWithRetry(url, src => downloadFile(src, dest));
}

async function downloadBunBinary(binary: BunBinary): Promise<void> {
    const platformDir = path.join(VENDOR_DIR, `${binary.platform}-${binary.arch}`);
    const binaryPath = path.join(platformDir, binary.filename);
    const zipPath = path.join(platformDir, 'bun.zip');
    const versionStampPath = path.join(platformDir, '.version');

    const stamp = binary.variant ? `${BUN_VERSION}-${binary.variant}` : BUN_VERSION;

    // Skip only if the existing binary matches the pinned version and build
    if (fs.existsSync(binaryPath)) {
        const stampedVersion = fs.existsSync(versionStampPath) ? fs.readFileSync(versionStampPath, 'utf8').trim() : null;
        if (stampedVersion === stamp) {
            console.log(`✓ ${binary.filename} v${BUN_VERSION} already exists`);
            return;
        }
        console.log(`Replacing ${binary.platform}-${binary.arch} bun ${stampedVersion ?? '(unknown version)'} with v${BUN_VERSION}...`);
        fs.rmSync(binaryPath, { force: true });
    }

    console.log(`Downloading ${binary.filename}...`);

    // Create directory
    fs.mkdirSync(platformDir, { recursive: true });

    // Download zip
    await downloadFileWithRetry(binary.url, zipPath);

    // Extract zip
    console.log(`Extracting ${binary.filename}...`);

    if (process.platform === 'win32') {
        execSync(`powershell -command "Expand-Archive -Path '${zipPath}' -DestinationPath '${platformDir}' -Force"`, {
            stdio: 'inherit',
        });
    } else {
        execSync(`unzip -o "${zipPath}" -d "${platformDir}"`, { stdio: 'inherit' });
    }

    // Find and rename the extracted binary
    const extractedDir = fs.readdirSync(platformDir).find(f => f.startsWith('bun-') && fs.statSync(path.join(platformDir, f)).isDirectory());

    if (extractedDir) {
        const extractedBinaryName = binary.platform === 'win32' ? 'bun.exe' : 'bun';
        const extractedBinaryPath = path.join(platformDir, extractedDir, extractedBinaryName);
        if (fs.existsSync(extractedBinaryPath)) {
            // Copy instead of rename to avoid issues
            fs.copyFileSync(extractedBinaryPath, binaryPath);
            // Clean up extracted directory and __MACOSX
            fs.rmSync(path.join(platformDir, extractedDir), { recursive: true, force: true });
            const macosxDir = path.join(platformDir, '__MACOSX');
            if (fs.existsSync(macosxDir)) {
                fs.rmSync(macosxDir, { recursive: true, force: true });
            }
        }
    }

    // Make executable (Unix only)
    if (binary.platform !== 'win32') {
        fs.chmodSync(binaryPath, 0o755);
    }

    // Clean up zip
    fs.unlinkSync(zipPath);

    fs.writeFileSync(versionStampPath, `${stamp}\n`);

    console.log(`✓ ${binary.filename} v${BUN_VERSION} downloaded and extracted`);
}

async function main() {
    console.log(`Downloading Bun v${BUN_VERSION} binaries...`);
    console.log(`Target directory: ${VENDOR_DIR}\n`);

    // Create vendor directory
    fs.mkdirSync(VENDOR_DIR, { recursive: true });

    // Download all binaries
    for (const binary of BINARIES) {
        try {
            await downloadBunBinary(binary);
        } catch (error) {
            console.error(`Failed to download ${binary.filename}:`, error);
            process.exit(1);
        }
    }

    console.log('\n✓ All Bun binaries downloaded successfully');
}

main().catch(console.error);
