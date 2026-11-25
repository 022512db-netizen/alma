/**
 * Stage the pinned LibreOffice runtime into `vendor/libreoffice/<platform>-<arch>`
 * for local development.
 *
 * This is NO LONGER part of `pnpm download-vendors`: the runtime is not shipped
 * in the installers any more (it doubled the Windows installer to 905MB), the
 * app downloads it on demand at first use. Run this by hand only when you want
 * a dev checkout to resolve the renderer from `vendor/` without any download at
 * runtime — `pnpm download-presentation-renderer`.
 *
 * The artifact table, extraction and checksum logic live in
 * electron/presentations/rendererArtifacts.ts so the build-time and runtime
 * paths cannot drift apart.
 */

import fs from 'node:fs';
import path from 'node:path';
import { randomUUID } from 'node:crypto';
import { pathToFileURL } from 'node:url';
import {
    LIBREOFFICE_VERSION,
    extractPresentationRenderer,
    fileSha256,
    isRendererTreeComplete,
    presentationRendererArtifact,
    rendererPlatformDirName,
    type PresentationRendererArtifact,
} from '../electron/presentations/rendererArtifacts';
import { resumableDownload } from '../electron/resumable-download';

export async function stagePresentationRenderer(
    input: {
        artifact?: PresentationRendererArtifact;
        vendorRoot?: string;
    } = {}
): Promise<string> {
    const artifact = input.artifact ?? presentationRendererArtifact();
    const vendorRoot = input.vendorRoot ?? path.join(process.cwd(), 'vendor', 'libreoffice');
    const platformDir = path.join(vendorRoot, rendererPlatformDirName(artifact.platform, artifact.arch));
    const executable = path.join(platformDir, artifact.executablePath);
    if (isRendererTreeComplete(platformDir, artifact)) {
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
        let lastLoggedAt = 0;
        // The first source that still has the release; /stable/ drops it at
        // the next point release, the archive keeps it.
        let downloaded = false;
        for (const url of artifact.urls) {
            try {
                await resumableDownload(url, archivePath, {
                    onWarn: message => console.warn(message),
                    onProgress: (transferred, total) => {
                        const now = Date.now();
                        if (now - lastLoggedAt < 3_000) return;
                        lastLoggedAt = now;
                        const percent = total ? ((transferred / total) * 100).toFixed(0) : '?';
                        console.log(`  ${percent}% (${(transferred / 1_000_000).toFixed(0)}MB)`);
                    },
                });
                downloaded = true;
                break;
            } catch (error) {
                console.warn(`  ${url}: ${error instanceof Error ? error.message : String(error)}`);
            }
        }
        if (!downloaded) throw new Error(`LibreOffice ${LIBREOFFICE_VERSION} could not be downloaded from any source`);
        const actualHash = await fileSha256(archivePath);
        if (actualHash !== artifact.sha256) {
            throw new Error(`Presentation renderer checksum mismatch: expected ${artifact.sha256}, received ${actualHash}`);
        }
        await extractPresentationRenderer({ artifact, archivePath, outputDir, workDir });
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
