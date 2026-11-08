/**
 * Download RTK (Rust Token Killer) binaries for bundling with Electron app.
 * Run this script before building to ensure RTK binaries are available.
 *
 * RTK is used as a drop-in CLI proxy that compresses tool output to minimize
 * LLM token consumption. See: https://github.com/rtk-ai/rtk
 */

import * as fs from 'fs';
import * as path from 'path';
import * as https from 'https';
import { execSync } from 'child_process';

const RTK_VERSION = 'v0.29.0';

interface RtkBinary {
    platform: string;
    arch: string;
    url: string;
    filename: string;
    archiveType: 'tar.gz' | 'zip';
}

const BINARIES: RtkBinary[] = [
    {
        platform: 'darwin',
        arch: 'arm64',
        url: `https://github.com/rtk-ai/rtk/releases/download/${RTK_VERSION}/rtk-aarch64-apple-darwin.tar.gz`,
        filename: 'rtk',
        archiveType: 'tar.gz',
    },
    {
        platform: 'darwin',
        arch: 'x64',
        url: `https://github.com/rtk-ai/rtk/releases/download/${RTK_VERSION}/rtk-x86_64-apple-darwin.tar.gz`,
        filename: 'rtk',
        archiveType: 'tar.gz',
    },
    {
        platform: 'linux',
        arch: 'x64',
        url: `https://github.com/rtk-ai/rtk/releases/download/${RTK_VERSION}/rtk-x86_64-unknown-linux-musl.tar.gz`,
        filename: 'rtk',
        archiveType: 'tar.gz',
    },
    {
        platform: 'linux',
        arch: 'arm64',
        url: `https://github.com/rtk-ai/rtk/releases/download/${RTK_VERSION}/rtk-aarch64-unknown-linux-gnu.tar.gz`,
        filename: 'rtk',
        archiveType: 'tar.gz',
    },
    {
        platform: 'win32',
        arch: 'x64',
        url: `https://github.com/rtk-ai/rtk/releases/download/${RTK_VERSION}/rtk-x86_64-pc-windows-msvc.zip`,
        filename: 'rtk.exe',
        archiveType: 'zip',
    },
];

const VENDOR_DIR = path.join(process.cwd(), 'vendor', 'rtk');

async function downloadFile(url: string, dest: string): Promise<void> {
    return new Promise((resolve, reject) => {
        const file = fs.createWriteStream(dest);

        const request = (urlStr: string) => {
            https
                .get(urlStr, response => {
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

/** One transient CDN/TLS hiccup must not fail a whole platform's release build. */
// GitHub's release downloads fail in bursts of 504s that last minutes, not
// seconds: retry for about three minutes before giving up.
async function downloadFileWithRetry(url: string, dest: string, attempts = 8): Promise<void> {
    for (let attempt = 1; ; attempt++) {
        try {
            await downloadFile(url, dest);
            return;
        } catch (err) {
            if (attempt >= attempts) throw err;
            console.warn(`Download failed (attempt ${attempt}/${attempts}): ${err instanceof Error ? err.message : err} — retrying...`);
            await new Promise(resolve => setTimeout(resolve, Math.min(attempt * 5000, 30000)));
        }
    }
}

async function downloadRtkBinary(binary: RtkBinary): Promise<void> {
    const platformDir = path.join(VENDOR_DIR, `${binary.platform}-${binary.arch}`);
    const binaryPath = path.join(platformDir, binary.filename);

    if (fs.existsSync(binaryPath)) {
        console.log(`✓ ${binary.platform}-${binary.arch}/${binary.filename} already exists`);
        return;
    }

    console.log(`Downloading RTK for ${binary.platform}-${binary.arch}...`);

    fs.mkdirSync(platformDir, { recursive: true });

    const archiveExt = binary.archiveType === 'zip' ? 'zip' : 'tar.gz';
    const archivePath = path.join(platformDir, `rtk.${archiveExt}`);

    await downloadFileWithRetry(binary.url, archivePath);

    console.log(`Extracting ${binary.filename}...`);

    if (binary.archiveType === 'zip') {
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

    if (binary.platform !== 'win32') {
        fs.chmodSync(binaryPath, 0o755);
    }

    fs.unlinkSync(archivePath);

    if (!fs.existsSync(binaryPath)) {
        throw new Error(`Expected binary not found after extraction: ${binaryPath}`);
    }

    console.log(`✓ ${binary.platform}-${binary.arch}/${binary.filename} downloaded and extracted`);
}

async function main() {
    console.log(`Downloading RTK ${RTK_VERSION} binaries...`);
    console.log(`Target directory: ${VENDOR_DIR}\n`);

    fs.mkdirSync(VENDOR_DIR, { recursive: true });

    for (const binary of BINARIES) {
        try {
            await downloadRtkBinary(binary);
        } catch (error) {
            console.error(`Failed to download ${binary.platform}-${binary.arch}/${binary.filename}:`, error);
            process.exit(1);
        }
    }

    console.log('\n✓ All RTK binaries downloaded successfully');
}

main().catch(console.error);
