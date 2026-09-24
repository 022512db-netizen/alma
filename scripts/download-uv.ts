/**
 * Download uv binaries for bundling with Electron app.
 * Run this script before building to ensure uv binaries are available.
 *
 * uv is used for automatic Python installation and fast dependency management
 * during local TTS setup.
 */

import * as fs from 'fs';
import * as path from 'path';
import * as https from 'https';
import { execSync } from 'child_process';

const UV_VERSION = '0.6.6';

interface UvBinary {
    platform: string;
    arch: string;
    url: string;
    filename: string;
    archiveName: string;
}

const BINARIES: UvBinary[] = [
    {
        platform: 'darwin',
        arch: 'arm64',
        url: `https://github.com/astral-sh/uv/releases/download/${UV_VERSION}/uv-aarch64-apple-darwin.tar.gz`,
        filename: 'uv',
        archiveName: `uv-aarch64-apple-darwin`,
    },
    {
        platform: 'darwin',
        arch: 'x64',
        url: `https://github.com/astral-sh/uv/releases/download/${UV_VERSION}/uv-x86_64-apple-darwin.tar.gz`,
        filename: 'uv',
        archiveName: `uv-x86_64-apple-darwin`,
    },
    {
        platform: 'linux',
        arch: 'x64',
        url: `https://github.com/astral-sh/uv/releases/download/${UV_VERSION}/uv-x86_64-unknown-linux-gnu.tar.gz`,
        filename: 'uv',
        archiveName: `uv-x86_64-unknown-linux-gnu`,
    },
    {
        platform: 'linux',
        arch: 'arm64',
        url: `https://github.com/astral-sh/uv/releases/download/${UV_VERSION}/uv-aarch64-unknown-linux-gnu.tar.gz`,
        filename: 'uv',
        archiveName: `uv-aarch64-unknown-linux-gnu`,
    },
    {
        platform: 'win32',
        arch: 'x64',
        url: `https://github.com/astral-sh/uv/releases/download/${UV_VERSION}/uv-x86_64-pc-windows-msvc.zip`,
        filename: 'uv.exe',
        archiveName: `uv-x86_64-pc-windows-msvc`,
    },
];

const VENDOR_DIR = path.join(process.cwd(), 'vendor', 'uv');

async function downloadFile(url: string, dest: string): Promise<void> {
    return new Promise((resolve, reject) => {
        const file = fs.createWriteStream(dest);

        const request = (urlStr: string) => {
            https
                .get(urlStr, response => {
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
                    // The partial file may never have been created — a bare
                    // unlinkSync here threw ENOENT and MASKED the real network
                    // error (killed a release build on a transient TLS hiccup).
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

/** One transient CDN/TLS hiccup must not fail a whole platform's release build. */
async function downloadFileWithRetry(url: string, dest: string, attempts = 3): Promise<void> {
    for (let attempt = 1; ; attempt++) {
        try {
            await downloadFile(url, dest);
            return;
        } catch (err) {
            if (attempt >= attempts) throw err;
            console.warn(`Download failed (attempt ${attempt}/${attempts}): ${err instanceof Error ? err.message : err} — retrying...`);
            await new Promise(resolve => setTimeout(resolve, attempt * 2000));
        }
    }
}

async function downloadUvBinary(binary: UvBinary): Promise<void> {
    const platformDir = path.join(VENDOR_DIR, `${binary.platform}-${binary.arch}`);
    const binaryPath = path.join(platformDir, binary.filename);

    // Check if binary already exists
    if (fs.existsSync(binaryPath)) {
        console.log(`✓ ${binary.platform}-${binary.arch}/${binary.filename} already exists`);
        return;
    }

    console.log(`Downloading uv for ${binary.platform}-${binary.arch}...`);

    // Create directory
    fs.mkdirSync(platformDir, { recursive: true });

    const isZip = binary.url.endsWith('.zip');
    const archivePath = path.join(platformDir, isZip ? 'uv.zip' : 'uv.tar.gz');

    // Download archive
    await downloadFileWithRetry(binary.url, archivePath);

    // Extract
    console.log(`Extracting ${binary.platform}-${binary.arch}...`);

    if (isZip) {
        if (process.platform === 'win32') {
            execSync(`powershell -command "Expand-Archive -Path '${archivePath}' -DestinationPath '${platformDir}' -Force"`, {
                stdio: 'inherit',
            });
        } else {
            execSync(`unzip -o "${archivePath}" -d "${platformDir}"`, { stdio: 'inherit' });
        }
    } else {
        execSync(`tar -xzf "${archivePath}" -C "${platformDir}"`, { stdio: 'inherit' });
    }

    // The archive extracts to a subdirectory, move the binary up
    const extractedBinaryPath = path.join(platformDir, binary.archiveName, binary.filename);
    if (fs.existsSync(extractedBinaryPath)) {
        fs.copyFileSync(extractedBinaryPath, binaryPath);
        fs.rmSync(path.join(platformDir, binary.archiveName), { recursive: true, force: true });
    }

    // Clean up __MACOSX if present
    const macosxDir = path.join(platformDir, '__MACOSX');
    if (fs.existsSync(macosxDir)) {
        fs.rmSync(macosxDir, { recursive: true, force: true });
    }

    // Make executable (Unix only)
    if (binary.platform !== 'win32') {
        fs.chmodSync(binaryPath, 0o755);
    }

    // Clean up archive
    fs.unlinkSync(archivePath);

    console.log(`✓ ${binary.platform}-${binary.arch}/${binary.filename} downloaded and extracted`);
}

async function main() {
    console.log(`Downloading uv v${UV_VERSION} binaries...`);
    console.log(`Target directory: ${VENDOR_DIR}\n`);

    // Create vendor directory
    fs.mkdirSync(VENDOR_DIR, { recursive: true });

    // Download all binaries
    for (const binary of BINARIES) {
        try {
            await downloadUvBinary(binary);
        } catch (error) {
            console.error(`Failed to download ${binary.platform}-${binary.arch}:`, error);
            process.exit(1);
        }
    }

    console.log('\n✓ All uv binaries downloaded successfully');
}

main().catch(console.error);
