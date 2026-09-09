/**
 * Download and stage the exact LibreOffice runtime used to render generated
 * presentations before delivery. Only the current release runner's platform
 * and architecture are downloaded; electron-builder packages that staged tree.
 */

import fs from 'node:fs';
import path from 'node:path';
import https from 'node:https';
import { randomUUID, createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';

export const LIBREOFFICE_VERSION = '26.2.6';
const RELEASE_ROOT = `https://download.documentfoundation.org/libreoffice/stable/${LIBREOFFICE_VERSION}`;

export interface PresentationRendererArtifact {
    platform: NodeJS.Platform;
    arch: NodeJS.Architecture;
    url: string;
    sha256: string;
    archiveName: string;
    executablePath: string;
    archiveType: 'dmg' | 'msi' | 'deb.tar.gz';
}

export const PRESENTATION_RENDERER_ARTIFACTS: readonly PresentationRendererArtifact[] = [
    {
        platform: 'darwin',
        arch: 'arm64',
        url: `${RELEASE_ROOT}/mac/aarch64/LibreOffice_${LIBREOFFICE_VERSION}_MacOS_aarch64.dmg`,
        sha256: '94bb3248df074c225490a8a6d1d9dc87c7d6783dbb7a8e9f0d0c3d94348552af',
        archiveName: 'LibreOffice.dmg',
        executablePath: 'LibreOffice.app/Contents/MacOS/soffice',
        archiveType: 'dmg',
    },
    {
        platform: 'darwin',
        arch: 'x64',
        url: `${RELEASE_ROOT}/mac/x86_64/LibreOffice_${LIBREOFFICE_VERSION}_MacOS_x86-64.dmg`,
        sha256: '135b8a95b8133396d54bf8e726dbc0066145efa0d785963fc3d4592acbfcfe5b',
        archiveName: 'LibreOffice.dmg',
        executablePath: 'LibreOffice.app/Contents/MacOS/soffice',
        archiveType: 'dmg',
    },
    {
        platform: 'win32',
        arch: 'x64',
        url: `${RELEASE_ROOT}/win/x86_64/LibreOffice_${LIBREOFFICE_VERSION}_Win_x86-64.msi`,
        sha256: 'f9877032fd908beb9c0ddf06df4af5c2e85f419c42e14876c4cce5aae5fb2660',
        archiveName: 'LibreOffice.msi',
        executablePath: 'program/soffice.exe',
        archiveType: 'msi',
    },
    {
        platform: 'linux',
        arch: 'x64',
        url: `${RELEASE_ROOT}/deb/x86_64/LibreOffice_${LIBREOFFICE_VERSION}_Linux_x86-64_deb.tar.gz`,
        sha256: 'fd0e8f8f2408dd2e5b90286e60f3f97cf566ba441cd48cfc5bcc68067303e0bc',
        archiveName: 'LibreOffice.tar.gz',
        executablePath: 'program/soffice',
        archiveType: 'deb.tar.gz',
    },
] as const;

export function presentationRendererArtifact(
    platform: NodeJS.Platform = process.platform,
    arch: NodeJS.Architecture = process.arch
): PresentationRendererArtifact {
    const artifact = PRESENTATION_RENDERER_ARTIFACTS.find(item => item.platform === platform && item.arch === arch);
    if (!artifact) throw new Error(`No bundled presentation renderer is available for ${platform}-${arch}`);
    return artifact;
}

function downloadFile(url: string, destination: string): Promise<void> {
    return new Promise((resolve, reject) => {
        const request = (currentUrl: string, redirectsLeft: number) => {
            https
                .get(currentUrl, response => {
                    if (response.statusCode && response.statusCode >= 300 && response.statusCode < 400 && response.headers.location) {
                        response.resume();
                        if (redirectsLeft === 0) {
                            reject(new Error(`Too many redirects while downloading ${url}`));
                            return;
                        }
                        request(new URL(response.headers.location, currentUrl).toString(), redirectsLeft - 1);
                        return;
                    }
                    if (response.statusCode !== 200) {
                        response.resume();
                        reject(new Error(`Presentation renderer download failed with HTTP ${response.statusCode ?? 'unknown'}`));
                        return;
                    }
                    const file = fs.createWriteStream(destination, { flags: 'wx' });
                    response.pipe(file);
                    file.on('finish', () =>
                        file.close(error => {
                            if (error) reject(error);
                            else resolve();
                        })
                    );
                    file.on('error', reject);
                    response.on('error', reject);
                })
                .on('error', reject);
        };
        request(url, 8);
    });
}

async function downloadWithRetry(url: string, destination: string, attempts = 3): Promise<void> {
    for (let attempt = 1; attempt <= attempts; attempt += 1) {
        try {
            fs.rmSync(destination, { force: true });
            await downloadFile(url, destination);
            return;
        } catch (error) {
            fs.rmSync(destination, { force: true });
            if (attempt === attempts) throw error;
            console.warn(`Renderer download failed (${attempt}/${attempts}); retrying in ${attempt * 2}s`);
            await new Promise(resolve => setTimeout(resolve, attempt * 2000));
        }
    }
}

function sha256(filePath: string): Promise<string> {
    return new Promise((resolve, reject) => {
        const hash = createHash('sha256');
        const stream = fs.createReadStream(filePath);
        stream.on('error', reject);
        stream.on('data', chunk => hash.update(chunk));
        stream.on('end', () => resolve(hash.digest('hex')));
    });
}

function findFile(root: string, basename: string): string | null {
    const queue = [root];
    while (queue.length > 0) {
        const current = queue.shift()!;
        for (const entry of fs.readdirSync(current, { withFileTypes: true })) {
            const candidate = path.join(current, entry.name);
            if (entry.isDirectory()) queue.push(candidate);
            else if (entry.isFile() && entry.name.toLowerCase() === basename.toLowerCase()) return candidate;
        }
    }
    return null;
}

function copyRuntimeRoot(executable: string, outputDir: string): void {
    const programDir = path.dirname(executable);
    const runtimeRoot = path.dirname(programDir);
    fs.cpSync(runtimeRoot, outputDir, { recursive: true });
}

export function copyMacAppBundle(appPath: string, outputDir: string): string {
    if (!fs.existsSync(appPath)) throw new Error('LibreOffice.app was not found in the mounted renderer image');
    const destination = path.join(outputDir, 'LibreOffice.app');
    fs.mkdirSync(outputDir, { recursive: true });
    // LibreOffice contains relative links such as Contents/MacOS/senddoc.
    // Resolving them while copying turns them into absolute links to the
    // temporary DMG mount, which break as soon as the image is detached and
    // later make electron-builder's signing traversal fail with ENOENT.
    fs.cpSync(appPath, destination, {
        recursive: true,
        preserveTimestamps: true,
        verbatimSymlinks: true,
    });
    return destination;
}

function extractMac(archivePath: string, outputDir: string, workDir: string): void {
    const mountPoint = path.join(workDir, 'mount');
    fs.mkdirSync(mountPoint, { recursive: true });
    execFileSync('hdiutil', ['attach', '-nobrowse', '-readonly', '-mountpoint', mountPoint, archivePath], { stdio: 'inherit' });
    try {
        const appPath = path.join(mountPoint, 'LibreOffice.app');
        copyMacAppBundle(appPath, outputDir);
    } finally {
        execFileSync('hdiutil', ['detach', mountPoint], { stdio: 'inherit' });
    }
}

function extractWindows(archivePath: string, outputDir: string, workDir: string): void {
    const extractionDir = path.join(workDir, 'msi');
    fs.mkdirSync(extractionDir, { recursive: true });
    execFileSync('msiexec.exe', ['/a', archivePath, '/qn', `TARGETDIR=${extractionDir}`], { stdio: 'inherit' });
    const executable = findFile(extractionDir, 'soffice.exe');
    if (!executable) throw new Error('soffice.exe was not found after administrative MSI extraction');
    copyRuntimeRoot(executable, outputDir);
}

function extractLinux(archivePath: string, outputDir: string, workDir: string): void {
    const archiveDir = path.join(workDir, 'archive');
    const extractionDir = path.join(workDir, 'deb-root');
    fs.mkdirSync(archiveDir, { recursive: true });
    fs.mkdirSync(extractionDir, { recursive: true });
    execFileSync('tar', ['-xzf', archivePath, '-C', archiveDir], { stdio: 'inherit' });
    const debs: string[] = [];
    const queue = [archiveDir];
    while (queue.length > 0) {
        const current = queue.shift()!;
        for (const entry of fs.readdirSync(current, { withFileTypes: true })) {
            const candidate = path.join(current, entry.name);
            if (entry.isDirectory()) queue.push(candidate);
            else if (entry.isFile() && entry.name.endsWith('.deb')) debs.push(candidate);
        }
    }
    if (debs.length === 0) throw new Error('No LibreOffice .deb packages were found in the renderer archive');
    for (const deb of debs) execFileSync('dpkg-deb', ['-x', deb, extractionDir], { stdio: 'inherit' });
    const executable = findFile(extractionDir, 'soffice');
    if (!executable) throw new Error('soffice was not found after extracting LibreOffice packages');
    copyRuntimeRoot(executable, outputDir);
}

export async function stagePresentationRenderer(
    input: {
        artifact?: PresentationRendererArtifact;
        vendorRoot?: string;
    } = {}
): Promise<string> {
    const artifact = input.artifact ?? presentationRendererArtifact();
    const vendorRoot = input.vendorRoot ?? path.join(process.cwd(), 'vendor', 'libreoffice');
    const platformDir = path.join(vendorRoot, `${artifact.platform}-${artifact.arch}`);
    const executable = path.join(platformDir, artifact.executablePath);
    const stampPath = path.join(platformDir, '.version');
    const expectedStamp = `${LIBREOFFICE_VERSION}\n${artifact.sha256}\n`;
    if (fs.existsSync(executable) && fs.existsSync(stampPath) && fs.readFileSync(stampPath, 'utf8') === expectedStamp) {
        console.log(`✓ LibreOffice ${LIBREOFFICE_VERSION} renderer already staged for ${artifact.platform}-${artifact.arch}`);
        return executable;
    }

    fs.mkdirSync(vendorRoot, { recursive: true });
    const workDir = path.join(vendorRoot, `.renderer-${artifact.platform}-${artifact.arch}-${randomUUID()}`);
    const outputDir = path.join(workDir, 'output');
    const archivePath = path.join(workDir, artifact.archiveName);
    fs.mkdirSync(workDir, { recursive: true });
    try {
        console.log(`Downloading LibreOffice ${LIBREOFFICE_VERSION} for ${artifact.platform}-${artifact.arch}...`);
        await downloadWithRetry(artifact.url, archivePath);
        const actualHash = await sha256(archivePath);
        if (actualHash !== artifact.sha256) {
            throw new Error(`Presentation renderer checksum mismatch: expected ${artifact.sha256}, received ${actualHash}`);
        }
        if (artifact.archiveType === 'dmg') extractMac(archivePath, outputDir, workDir);
        else if (artifact.archiveType === 'msi') extractWindows(archivePath, outputDir, workDir);
        else extractLinux(archivePath, outputDir, workDir);

        const stagedExecutable = path.join(outputDir, artifact.executablePath);
        if (!fs.existsSync(stagedExecutable)) throw new Error(`Renderer executable missing after extraction: ${stagedExecutable}`);
        if (artifact.platform !== 'win32') fs.chmodSync(stagedExecutable, 0o755);
        fs.writeFileSync(path.join(outputDir, '.version'), expectedStamp);
        fs.rmSync(platformDir, { recursive: true, force: true });
        fs.renameSync(outputDir, platformDir);
        console.log(`✓ Staged presentation renderer at ${executable}`);
        return executable;
    } finally {
        fs.rmSync(workDir, { recursive: true, force: true });
    }
}

async function main(): Promise<void> {
    await stagePresentationRenderer();
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
    main().catch(error => {
        console.error(error);
        process.exitCode = 1;
    });
}
