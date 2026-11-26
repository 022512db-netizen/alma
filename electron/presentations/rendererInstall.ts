/**
 * On-demand install of the LibreOffice presentation renderer.
 *
 * The runtime used to be baked into every installer (`vendor/libreoffice` in
 * electron-builder.yml), which is what took the Windows NSIS installer from
 * 502MB to 905MB in v0.4.32 and made updates on flaky links look endless.
 * Now nothing ships: the first render that actually needs LibreOffice fetches
 * it — resumably — into the user's data directory, and a machine that already
 * has LibreOffice installed never downloads anything at all.
 */

import { app } from '../headless/electron-shim';
import fs from 'node:fs';
import fsp from 'node:fs/promises';
import path from 'node:path';
import { randomUUID } from 'node:crypto';
import { getProxyNodeAgent } from '../network';
import { resumableDownload } from '../resumable-download';
import {
    LIBREOFFICE_VERSION,
    developmentRendererCandidates,
    extractPresentationRenderer,
    fileSha256,
    installedRendererCandidates,
    isRendererTreeComplete,
    packagedRendererCandidates,
    presentationRendererArtifact,
    rendererPlatformDirName,
    systemRendererCandidates,
    type PresentationRendererArtifact,
} from './rendererArtifacts';

const LOG_PREFIX = '[presentation-renderer]';
const PROGRESS_LOG_INTERVAL_MS = 3_000;

export type PresentationRendererInstallStatus = 'idle' | 'downloading' | 'extracting' | 'ready' | 'failed';

export interface PresentationRendererInstallState {
    status: PresentationRendererInstallStatus;
    /** 0-100 for the download phase; 100 once extraction starts. */
    percent: number;
    transferred: number;
    total: number;
    version: string;
    error?: string;
}

let state: PresentationRendererInstallState = { status: 'idle', percent: 0, transferred: 0, total: 0, version: LIBREOFFICE_VERSION };
let inFlight: Promise<string> | null = null;

export function getPresentationRendererInstallState(): PresentationRendererInstallState {
    return { ...state };
}

export function presentationRendererInstallRoot(): string {
    return path.join(app.getPath('userData'), 'libreoffice');
}

function megabytes(bytes: number): string {
    return `${(bytes / 1_000_000).toFixed(0)}MB`;
}

async function firstAccessible(candidates: string[]): Promise<string | undefined> {
    for (const candidate of candidates) {
        try {
            await fsp.access(candidate, fs.constants.X_OK);
            return candidate;
        } catch {
            // Try the next location.
        }
    }
    return undefined;
}

function resolutionCandidates(resourcesPath: string, developmentRoot?: string): string[] {
    return [
        // Kept so an installer that still bundles the runtime (and installs
        // made before v0.4.34) keeps working without a download.
        ...packagedRendererCandidates(resourcesPath),
        ...(developmentRoot ? developmentRendererCandidates(developmentRoot) : []),
        ...installedRendererCandidates(presentationRendererInstallRoot()),
        ...systemRendererCandidates(),
    ];
}

/**
 * Fetch the archive from the first source that has it. A source that is gone
 * (the mirrored /stable/ tree drops a version at the next point release) fails
 * fast and the next one is tried; the checksum is the same for all of them.
 */
async function downloadVerifiedArchive(artifact: PresentationRendererArtifact, archivePath: string): Promise<void> {
    const failures: string[] = [];
    for (const url of artifact.urls) {
        try {
            await downloadFrom(url, artifact, archivePath);
            return;
        } catch (error) {
            const message = error instanceof Error ? error.message : String(error);
            failures.push(message);
            // A partial file is kept: every source serves the same bytes, the
            // next one resumes it, and the checksum catches any mismatch.
            console.warn(`${LOG_PREFIX} ${url} failed: ${message}`);
        }
    }
    throw new Error(`Could not download LibreOffice ${LIBREOFFICE_VERSION}: ${failures.join('; ')}`);
}

async function downloadFrom(url: string, artifact: PresentationRendererArtifact, archivePath: string): Promise<void> {
    for (let attempt = 1; ; attempt += 1) {
        state = { status: 'downloading', percent: 0, transferred: 0, total: 0, version: LIBREOFFICE_VERSION };
        console.log(`${LOG_PREFIX} downloading LibreOffice ${LIBREOFFICE_VERSION} for ${artifact.platform}-${artifact.arch} from ${url}`);
        let lastLoggedAt = 0;
        await resumableDownload(url, archivePath, {
            agent: getProxyNodeAgent,
            onWarn: message => console.warn(`${LOG_PREFIX} ${message}`),
            onProgress: (transferred, total) => {
                state = {
                    ...state,
                    status: 'downloading',
                    transferred,
                    total: total ?? state.total,
                    percent: total ? (transferred / total) * 100 : 0,
                };
                const now = Date.now();
                if (now - lastLoggedAt < PROGRESS_LOG_INTERVAL_MS) return;
                lastLoggedAt = now;
                console.log(`${LOG_PREFIX} ${state.percent.toFixed(0)}% (${megabytes(transferred)}${total ? ` / ${megabytes(total)}` : ''})`);
            },
        });

        const actualHash = await fileSha256(archivePath);
        if (actualHash === artifact.sha256) return;
        // A resumed `.part` can be stitched from two different origin
        // responses; throwing away the archive and starting clean is the
        // only honest recovery, but only once — a persistent mismatch is
        // a changed release, not a transfer glitch.
        fs.rmSync(archivePath, { force: true });
        if (attempt >= 2) {
            throw new Error(`Presentation renderer checksum mismatch: expected ${artifact.sha256}, received ${actualHash}`);
        }
        console.warn(`${LOG_PREFIX} checksum mismatch (${actualHash}); re-downloading from scratch`);
    }
}

async function performInstall(artifact: PresentationRendererArtifact): Promise<string> {
    const root = presentationRendererInstallRoot();
    const platformDir = path.join(root, rendererPlatformDirName(artifact.platform, artifact.arch));
    if (isRendererTreeComplete(platformDir, artifact)) {
        state = { ...state, status: 'ready', percent: 100, error: undefined };
        return path.join(platformDir, artifact.executablePath);
    }

    fs.mkdirSync(root, { recursive: true });
    const downloadDir = path.join(root, '.download');
    fs.mkdirSync(downloadDir, { recursive: true });
    const archivePath = path.join(downloadDir, artifact.archiveName);
    const workDir = path.join(root, `.staging-${randomUUID()}`);
    const outputDir = path.join(workDir, 'output');
    fs.mkdirSync(workDir, { recursive: true });

    try {
        await downloadVerifiedArchive(artifact, archivePath);

        state = { ...state, status: 'extracting', percent: 100 };
        console.log(`${LOG_PREFIX} extracting the runtime`);
        await extractPresentationRenderer({ artifact, archivePath, outputDir, workDir });
        fs.rmSync(platformDir, { recursive: true, force: true });
        fs.renameSync(outputDir, platformDir);
        fs.rmSync(archivePath, { force: true });
        const executable = path.join(platformDir, artifact.executablePath);
        state = { ...state, status: 'ready', percent: 100, error: undefined };
        console.log(`${LOG_PREFIX} ready at ${executable}`);
        return executable;
    } catch (error) {
        const message = error instanceof Error ? error.message : String(error);
        state = { ...state, status: 'failed', error: message };
        console.error(`${LOG_PREFIX} install failed: ${message}`);
        throw error;
    } finally {
        fs.rmSync(workDir, { recursive: true, force: true });
    }
}

/**
 * Download and unpack the renderer if it is missing. Concurrent callers share
 * one install — the renderer is also fetched opportunistically when a
 * presentation project is created, so a render started minutes later usually
 * finds it already there.
 */
export function ensurePresentationRendererInstalled(): Promise<string> {
    if (!inFlight) {
        const artifact = presentationRendererArtifact();
        inFlight = performInstall(artifact).finally(() => {
            inFlight = null;
        });
    }
    return inFlight;
}

/** Fire-and-forget prefetch: never rejects, never blocks the caller. */
export function startPresentationRendererInstall(): void {
    ensurePresentationRendererInstalled().catch(() => undefined);
}

export function isPresentationRendererInstalling(): boolean {
    return inFlight !== null;
}

export interface ResolvePresentationRendererOptions {
    /**
     * Download the runtime when nothing is available (default true). Pass
     * false for surfaces that must answer immediately — the PPTX preview
     * route reports progress and lets the user retry instead of holding an
     * HTTP request open for a 400MB download.
     */
    install?: boolean;
}

export async function resolvePresentationRenderer(
    resourcesPath: string,
    developmentRoot?: string,
    options: ResolvePresentationRendererOptions = {}
): Promise<string> {
    const explicitPath = process.env.ALMA_PRESENTATION_RENDERER_PATH;
    if (explicitPath) {
        const resolved = await firstAccessible([explicitPath]);
        if (resolved) return resolved;
        throw new Error(`ALMA_PRESENTATION_RENDERER_PATH points at ${explicitPath}, which is not an executable file`);
    }

    const existing = await firstAccessible(resolutionCandidates(resourcesPath, developmentRoot));
    if (existing) return existing;

    if (options.install === false) {
        const current = getPresentationRendererInstallState();
        if (isPresentationRendererInstalling()) {
            throw new Error(
                `The presentation renderer is unavailable while LibreOffice ${LIBREOFFICE_VERSION} downloads (${current.percent.toFixed(0)}%). Try again once it finishes.`
            );
        }
        // A download that already failed is retried, but the user is told it
        // failed — and that installing LibreOffice themselves works too.
        const failed = current.status === 'failed' ? current.error : undefined;
        startPresentationRendererInstall();
        if (failed) {
            throw new Error(
                `The presentation renderer is unavailable: downloading LibreOffice failed (${failed}). Alma is trying again; installing LibreOffice from https://www.libreoffice.org/download/ also works — Alma finds it automatically.`
            );
        }
        throw new Error(
            `The presentation renderer is unavailable. Alma started downloading LibreOffice ${LIBREOFFICE_VERSION} (about 400MB, one time); try again once it finishes. An installed LibreOffice is used automatically instead.`
        );
    }

    return ensurePresentationRendererInstalled();
}
