/**
 * Download lark-cli (official Feishu/Lark CLI) binaries for bundling with the
 * Electron app. Run this script before building to ensure binaries are available.
 *
 * lark-cli powers the Feishu/Lark channel: QR-scan device-flow connection,
 * event bus (message receiving) and all OpenAPI calls.
 * See: https://github.com/larksuite/cli
 */

import * as fs from 'fs';
import * as path from 'path';
import * as https from 'https';
import { execSync } from 'child_process';

const LARK_CLI_VERSION = '1.0.51';

interface LarkCliBinary {
    platform: string;
    arch: string;
    url: string;
    filename: string;
    archiveType: 'tar.gz' | 'zip';
}

const RELEASE_BASE = `https://github.com/larksuite/cli/releases/download/v${LARK_CLI_VERSION}`;

const BINARIES: LarkCliBinary[] = [
    {
        platform: 'darwin',
        arch: 'arm64',
        url: `${RELEASE_BASE}/lark-cli-${LARK_CLI_VERSION}-darwin-arm64.tar.gz`,
        filename: 'lark-cli',
        archiveType: 'tar.gz',
    },
    {
        platform: 'darwin',
        arch: 'x64',
        url: `${RELEASE_BASE}/lark-cli-${LARK_CLI_VERSION}-darwin-amd64.tar.gz`,
        filename: 'lark-cli',
        archiveType: 'tar.gz',
    },
    {
        platform: 'linux',
        arch: 'x64',
        url: `${RELEASE_BASE}/lark-cli-${LARK_CLI_VERSION}-linux-amd64.tar.gz`,
        filename: 'lark-cli',
        archiveType: 'tar.gz',
    },
    {
        platform: 'linux',
        arch: 'arm64',
        url: `${RELEASE_BASE}/lark-cli-${LARK_CLI_VERSION}-linux-arm64.tar.gz`,
        filename: 'lark-cli',
        archiveType: 'tar.gz',
    },
    {
        platform: 'win32',
        arch: 'x64',
        url: `${RELEASE_BASE}/lark-cli-${LARK_CLI_VERSION}-windows-amd64.zip`,
        filename: 'lark-cli.exe',
        archiveType: 'zip',
    },
];

const VENDOR_DIR = path.join(process.cwd(), 'vendor', 'lark-cli');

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

async function downloadLarkCliBinary(binary: LarkCliBinary): Promise<void> {
    const platformDir = path.join(VENDOR_DIR, `${binary.platform}-${binary.arch}`);
    const binaryPath = path.join(platformDir, binary.filename);

    if (fs.existsSync(binaryPath)) {
        console.log(`✓ ${binary.platform}-${binary.arch}/${binary.filename} already exists`);
        return;
    }

    console.log(`Downloading lark-cli for ${binary.platform}-${binary.arch}...`);

    fs.mkdirSync(platformDir, { recursive: true });

    const archiveExt = binary.archiveType === 'zip' ? 'zip' : 'tar.gz';
    const archivePath = path.join(platformDir, `lark-cli.${archiveExt}`);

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

    // The archive also ships CHANGELOG.md / LICENSE / README.md — drop them to keep
    // the extraResources payload to just the binary.
    for (const extra of ['CHANGELOG.md', 'LICENSE', 'README.md']) {
        const p = path.join(platformDir, extra);
        if (fs.existsSync(p)) fs.unlinkSync(p);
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
    console.log(`Downloading lark-cli v${LARK_CLI_VERSION} binaries...`);
    console.log(`Target directory: ${VENDOR_DIR}\n`);

    fs.mkdirSync(VENDOR_DIR, { recursive: true });

    for (const binary of BINARIES) {
        try {
            await downloadLarkCliBinary(binary);
        } catch (error) {
            console.error(`Failed to download ${binary.platform}-${binary.arch}/${binary.filename}:`, error);
            process.exit(1);
        }
    }

    console.log('\n✓ All lark-cli binaries downloaded successfully');
}

main().catch(console.error);
