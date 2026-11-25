/**
 * Where the LibreOffice presentation renderer lives, and how a release archive
 * becomes a usable runtime tree.
 *
 * The runtime is NOT bundled into the installers any more: at ~400MB unpacked
 * it took the Windows installer from 502MB (v0.4.30) to 905MB (v0.4.32), which
 * is what made updates on flaky links look like they downloaded forever. It is
 * now fetched on demand the first time a presentation actually has to be
 * rendered — see rendererInstall.ts.
 *
 * Node-only on purpose (no `electron` import): the vendor staging script runs
 * this under tsx, and electron/presentations/renderer.ts runs inside a worker
 * thread where `electron` is unavailable.
 */

import fs from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { spawn } from 'node:child_process';

export const LIBREOFFICE_VERSION = '26.2.7';
/**
 * The release candidate that became LIBREOFFICE_VERSION. The archive names
 * files by it (old/26.2.7.3/…/LibreOffice_26.2.7.3_…) and keeps them for good,
 * while /stable/ drops a version as soon as the next point release lands —
 * which is how a pinned 26.2.6 turned every first-time download into a 404.
 */
export const LIBREOFFICE_BUILD = '26.2.7.3';
const STABLE_ROOT = `https://download.documentfoundation.org/libreoffice/stable/${LIBREOFFICE_VERSION}`;
const ARCHIVE_ROOT = `https://downloadarchive.documentfoundation.org/libreoffice/old/${LIBREOFFICE_BUILD}`;

/**
 * The same bytes from the mirrored /stable/ tree (fast, nearby mirror) and
 * from the permanent archive (one host, never removed). Checksums are of
 * those bytes, so either source is verified the same way.
 */
function releaseUrls(dir: string, file: (version: string) => string): string[] {
    return [`${STABLE_ROOT}/${dir}/${file(LIBREOFFICE_VERSION)}`, `${ARCHIVE_ROOT}/${dir}/${file(LIBREOFFICE_BUILD)}`];
}

export interface PresentationRendererArtifact {
    platform: NodeJS.Platform;
    arch: NodeJS.Architecture;
    /** Tried in order; a source that is gone moves on to the next. */
    urls: readonly string[];
    sha256: string;
    archiveName: string;
    executablePath: string;
    archiveType: 'dmg' | 'msi' | 'deb.tar.gz';
}

export const PRESENTATION_RENDERER_ARTIFACTS: readonly PresentationRendererArtifact[] = [
    {
        platform: 'darwin',
        arch: 'arm64',
        urls: releaseUrls('mac/aarch64', v => `LibreOffice_${v}_MacOS_aarch64.dmg`),
        sha256: '58601808ae2b919c82dc7c4d6a26389de0e167f344ca48e5b6c9189218eb95ae',
        archiveName: 'LibreOffice.dmg',
        executablePath: 'LibreOffice.app/Contents/MacOS/soffice',
        archiveType: 'dmg',
    },
    {
        platform: 'darwin',
        arch: 'x64',
        urls: releaseUrls('mac/x86_64', v => `LibreOffice_${v}_MacOS_x86-64.dmg`),
        sha256: '26a830205c617cc624b2a83783ef46434a4d6c337c3a873f79c43012171f83de',
        archiveName: 'LibreOffice.dmg',
        executablePath: 'LibreOffice.app/Contents/MacOS/soffice',
        archiveType: 'dmg',
    },
    {
        platform: 'win32',
        arch: 'x64',
        urls: releaseUrls('win/x86_64', v => `LibreOffice_${v}_Win_x86-64.msi`),
        sha256: '480fecf759fc6393bd614fbf43753eb95a8198fc1a065d41b727e3b664cd1e59',
        archiveName: 'LibreOffice.msi',
        executablePath: 'program/soffice.exe',
        archiveType: 'msi',
    },
    {
        platform: 'linux',
        arch: 'x64',
        urls: releaseUrls('deb/x86_64', v => `LibreOffice_${v}_Linux_x86-64_deb.tar.gz`),
        sha256: '8cd04a88396a9230264ff784ec89cc090cbfd0960c192483ba2b80fa53939416',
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
    if (!artifact) throw new Error(`No presentation renderer is available for ${platform}-${arch}`);
    return artifact;
}

/** Marks an extracted tree as "this exact release, extracted completely". */
export function rendererVersionStamp(artifact: PresentationRendererArtifact): string {
    return `${LIBREOFFICE_VERSION}\n${artifact.sha256}\n`;
}

export function rendererPlatformDirName(platform: NodeJS.Platform = process.platform, arch: NodeJS.Architecture = process.arch): string {
    return `${platform}-${arch}`;
}

/** Executable locations inside one extracted runtime tree (mac has two layouts). */
export function rendererExecutableCandidates(root: string, platform: NodeJS.Platform = process.platform): string[] {
    if (platform === 'win32') return [path.join(root, 'program', 'soffice.exe')];
    if (platform === 'darwin') {
        return [path.join(root, 'LibreOffice.app', 'Contents', 'MacOS', 'soffice'), path.join(root, 'program', 'soffice')];
    }
    return [path.join(root, 'program', 'soffice')];
}

export function packagedRendererCandidates(resourcesPath: string, platform: NodeJS.Platform = process.platform): string[] {
    return rendererExecutableCandidates(path.join(resourcesPath, 'libreoffice'), platform);
}

export function developmentRendererCandidates(
    developmentRoot: string,
    platform: NodeJS.Platform = process.platform,
    arch: NodeJS.Architecture = process.arch
): string[] {
    return rendererExecutableCandidates(path.join(developmentRoot, 'vendor', 'libreoffice', rendererPlatformDirName(platform, arch)), platform);
}

export function installedRendererCandidates(
    installRoot: string,
    platform: NodeJS.Platform = process.platform,
    arch: NodeJS.Architecture = process.arch
): string[] {
    return rendererExecutableCandidates(path.join(installRoot, rendererPlatformDirName(platform, arch)), platform);
}

function listDir(dir: string): string[] {
    try {
        return fs.readdirSync(dir).sort().reverse();
    } catch {
        return [];
    }
}

/** `soffice` (and Linux's `libreoffice`) on PATH. */
export function pathRendererCandidates(platform: NodeJS.Platform = process.platform, env: Record<string, string | undefined> = process.env): string[] {
    const pathValue = platform === 'win32' ? (env.Path ?? env.PATH ?? '') : (env.PATH ?? '');
    const delimiter = platform === 'win32' ? ';' : ':';
    const join = platform === 'win32' ? path.win32.join : path.posix.join;
    const names = platform === 'win32' ? ['soffice.exe'] : platform === 'darwin' ? ['soffice'] : ['soffice', 'libreoffice'];
    const dirs = pathValue
        .split(delimiter)
        .map(dir => dir.trim().replace(/^"(.*)"$/, '$1'))
        .filter(Boolean);
    return dirs.flatMap(dir => names.map(name => join(dir, name)));
}

/**
 * A LibreOffice the user already has. Checked before downloading 400MB — a
 * machine that can already open a .pptx does not need Alma's copy. The pinned
 * download stays the fallback so a machine without one still works.
 *
 * The fixed locations come first because an app started from Finder, the
 * Start menu or a desktop launcher has a bare PATH. Flatpak's LibreOffice is
 * left out on purpose: its /tmp is private to the sandbox, so the profile and
 * output directories Alma hands it would not be the ones it writes.
 */
export function systemRendererCandidates(platform: NodeJS.Platform = process.platform, env: Record<string, string | undefined> = process.env): string[] {
    const candidates: string[] = [];
    if (platform === 'darwin') {
        const home = env.HOME ?? '';
        candidates.push(
            '/Applications/LibreOffice.app/Contents/MacOS/soffice',
            ...(home ? [path.join(home, 'Applications', 'LibreOffice.app', 'Contents', 'MacOS', 'soffice')] : []),
            // A renamed or side-by-side copy (LibreOffice Still, LibreOffice 25.8.app…).
            ...listDir('/Applications')
                .filter(name => /^LibreOffice.*\.app$/i.test(name) && name !== 'LibreOffice.app')
                .map(name => path.join('/Applications', name, 'Contents', 'MacOS', 'soffice')),
            '/opt/homebrew/bin/soffice',
            '/usr/local/bin/soffice'
        );
    } else if (platform === 'win32') {
        const roots = [
            env.ProgramFiles ?? 'C:\\Program Files',
            env['ProgramFiles(x86)'] ?? 'C:\\Program Files (x86)',
            env.ProgramW6432,
            env.LOCALAPPDATA ? path.win32.join(env.LOCALAPPDATA, 'Programs') : undefined,
        ].filter((root, index, all): root is string => Boolean(root) && all.indexOf(root) === index);
        // Explicitly win32 joins: these are Windows paths whatever host builds them.
        for (const root of roots) {
            candidates.push(path.win32.join(root, 'LibreOffice', 'program', 'soffice.exe'));
            for (const name of listDir(root)) {
                if (/^LibreOffice./i.test(name)) candidates.push(path.win32.join(root, name, 'program', 'soffice.exe'));
            }
        }
        if (env.USERPROFILE) {
            candidates.push(path.win32.join(env.USERPROFILE, 'scoop', 'apps', 'libreoffice', 'current', 'LibreOffice', 'program', 'soffice.exe'));
        }
    } else {
        candidates.push(
            '/usr/bin/soffice',
            '/usr/bin/libreoffice',
            '/usr/local/bin/soffice',
            '/usr/lib/libreoffice/program/soffice',
            '/usr/lib64/libreoffice/program/soffice',
            '/opt/libreoffice/program/soffice',
            // The Document Foundation's own packages: /opt/libreoffice26.2/…
            ...listDir('/opt')
                .filter(name => /^libreoffice./i.test(name))
                .map(name => path.posix.join('/opt', name, 'program', 'soffice')),
            '/snap/bin/libreoffice'
        );
    }
    candidates.push(...pathRendererCandidates(platform, env));
    return candidates.filter((candidate, index) => candidates.indexOf(candidate) === index);
}

interface RunOptions {
    /**
     * Build the Windows command line verbatim. msiexec parses its own command
     * line and requires the quotes around the PROPERTY *value*
     * (TARGETDIR="C:\\a b"); Node's default quoting wraps the whole token
     * ("TARGETDIR=C:\\a b"), which Windows Installer rejects — so a user whose
     * name contains a space would get an extraction that silently produced
     * nothing.
     */
    verbatim?: boolean;
    timeoutMs?: number;
}

function runTool(command: string, args: string[], options: RunOptions = {}): Promise<string> {
    return new Promise((resolve, reject) => {
        const child = spawn(command, args, {
            stdio: ['ignore', 'pipe', 'pipe'],
            windowsHide: true,
            windowsVerbatimArguments: options.verbatim ?? false,
        });
        let stdout = '';
        let stderr = '';
        let settled = false;
        const timer = options.timeoutMs
            ? setTimeout(() => {
                  if (settled) return;
                  settled = true;
                  child.kill('SIGKILL');
                  reject(new Error(`${command} exceeded ${options.timeoutMs}ms and was terminated`));
              }, options.timeoutMs)
            : undefined;
        child.stdout.on('data', chunk => {
            stdout += chunk.toString();
        });
        child.stderr.on('data', chunk => {
            stderr += chunk.toString();
        });
        child.on('error', error => {
            if (settled) return;
            settled = true;
            if (timer) clearTimeout(timer);
            reject(error);
        });
        child.on('close', code => {
            if (settled) return;
            settled = true;
            if (timer) clearTimeout(timer);
            if (code === 0) resolve(stdout);
            else reject(new Error(`${command} exited with code ${code}: ${(stderr || stdout).trim().slice(0, 2000)}`));
        });
    });
}

export function fileSha256(filePath: string): Promise<string> {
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

async function extractMac(archivePath: string, outputDir: string, workDir: string): Promise<void> {
    const mountPoint = path.join(workDir, 'mount');
    fs.mkdirSync(mountPoint, { recursive: true });
    await runTool('hdiutil', ['attach', '-nobrowse', '-readonly', '-mountpoint', mountPoint, archivePath], { timeoutMs: 10 * 60_000 });
    try {
        copyMacAppBundle(path.join(mountPoint, 'LibreOffice.app'), outputDir);
    } finally {
        await runTool('hdiutil', ['detach', mountPoint], { timeoutMs: 60_000 }).catch(() => undefined);
    }
}

/**
 * Windows Installer parses its own command line: a property value with a space
 * must be quoted as TARGETDIR="C:\\a b", and the path of the package itself
 * must be quoted separately. Node's default quoting wraps the whole token
 * ("TARGETDIR=C:\\a b"), which msiexec rejects — so these args are passed
 * verbatim, and any user whose account name contains a space still gets a
 * working extraction.
 */
export function msiAdministrativeInstallArgs(archivePath: string, extractionDir: string): string[] {
    return ['/a', `"${archivePath}"`, '/qn', `TARGETDIR="${extractionDir}"`];
}

async function extractWindows(archivePath: string, outputDir: string, workDir: string): Promise<void> {
    const extractionDir = path.join(workDir, 'msi');
    fs.mkdirSync(extractionDir, { recursive: true });
    await runTool('msiexec.exe', msiAdministrativeInstallArgs(archivePath, extractionDir), { verbatim: true, timeoutMs: 20 * 60_000 });
    const executable = findFile(extractionDir, 'soffice.exe');
    if (!executable) throw new Error('soffice.exe was not found after administrative MSI extraction');
    copyRuntimeRoot(executable, outputDir);
}

async function extractLinux(archivePath: string, outputDir: string, workDir: string): Promise<void> {
    const archiveDir = path.join(workDir, 'archive');
    const extractionDir = path.join(workDir, 'deb-root');
    fs.mkdirSync(archiveDir, { recursive: true });
    fs.mkdirSync(extractionDir, { recursive: true });
    await runTool('tar', ['-xzf', archivePath, '-C', archiveDir], { timeoutMs: 20 * 60_000 });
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
    for (const deb of debs) {
        try {
            await runTool('dpkg-deb', ['-x', deb, extractionDir], { timeoutMs: 10 * 60_000 });
        } catch (error) {
            const message = error instanceof Error ? error.message : String(error);
            if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
                // Fedora/Arch/AppImage have no dpkg-deb. Say so instead of
                // failing with a bare ENOENT the user cannot act on.
                throw new Error(
                    'Extracting the LibreOffice runtime on this distribution needs `dpkg-deb` (package `dpkg`). Install it, or install LibreOffice from your package manager, or set ALMA_PRESENTATION_RENDERER_PATH to an existing soffice.'
                );
            }
            throw new Error(`Failed to extract ${path.basename(deb)}: ${message}`);
        }
    }
    const executable = findFile(extractionDir, 'soffice');
    if (!executable) throw new Error('soffice was not found after extracting LibreOffice packages');
    copyRuntimeRoot(executable, outputDir);
}

/**
 * Turn a downloaded release archive into a self-contained runtime tree in
 * `outputDir`, stamped with the release it came from. `workDir` holds the
 * scratch mount/extraction and is the caller's to delete.
 */
export async function extractPresentationRenderer(input: {
    artifact: PresentationRendererArtifact;
    archivePath: string;
    outputDir: string;
    workDir: string;
}): Promise<string> {
    const { artifact, archivePath, outputDir, workDir } = input;
    if (artifact.archiveType === 'dmg') await extractMac(archivePath, outputDir, workDir);
    else if (artifact.archiveType === 'msi') await extractWindows(archivePath, outputDir, workDir);
    else await extractLinux(archivePath, outputDir, workDir);

    const executable = path.join(outputDir, artifact.executablePath);
    if (!fs.existsSync(executable)) throw new Error(`Renderer executable missing after extraction: ${executable}`);
    if (artifact.platform !== 'win32') fs.chmodSync(executable, 0o755);
    // Written last: a tree without the stamp is an interrupted extraction and
    // must be re-fetched rather than half-used.
    fs.writeFileSync(path.join(outputDir, '.version'), rendererVersionStamp(artifact));
    return executable;
}

/** True when `root` holds a complete extraction of exactly this release. */
export function isRendererTreeComplete(root: string, artifact: PresentationRendererArtifact): boolean {
    const stampPath = path.join(root, '.version');
    try {
        if (!fs.existsSync(path.join(root, artifact.executablePath))) return false;
        return fs.readFileSync(stampPath, 'utf8') === rendererVersionStamp(artifact);
    } catch {
        return false;
    }
}
