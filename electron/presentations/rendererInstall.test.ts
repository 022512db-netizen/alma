import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterAll, afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-renderer-install-'));

vi.mock('../headless/electron-shim', () => ({ app: { getPath: () => userDataDir } }));
vi.mock('../network', () => ({ getProxyNodeAgent: () => undefined }));

const downloads: string[] = [];
const goneUrls = new Set<string>();
vi.mock('../resumable-download', () => ({
    resumableDownload: async (url: string, dest: string) => {
        downloads.push(url);
        if (goneUrls.has(url)) throw new Error(`HTTP 404 fetching ${url}`);
        fs.mkdirSync(path.dirname(dest), { recursive: true });
        fs.writeFileSync(dest, 'archive');
    },
}));

const extractions: string[] = [];
vi.mock('./rendererArtifacts', async importOriginal => {
    const actual = await importOriginal<typeof import('./rendererArtifacts')>();
    return {
        ...actual,
        // The real checksum/extraction need a 400MB release archive; what this
        // file pins is the staging dance around them.
        fileSha256: async () => actual.presentationRendererArtifact().sha256,
        extractPresentationRenderer: async (input: Parameters<typeof actual.extractPresentationRenderer>[0]) => {
            extractions.push(input.archivePath);
            const executable = path.join(input.outputDir, input.artifact.executablePath);
            fs.mkdirSync(path.dirname(executable), { recursive: true });
            fs.writeFileSync(executable, 'soffice');
            fs.chmodSync(executable, 0o755);
            fs.writeFileSync(path.join(input.outputDir, '.version'), actual.rendererVersionStamp(input.artifact));
            return executable;
        },
    };
});

const { ensurePresentationRendererInstalled, presentationRendererInstallRoot, resolvePresentationRenderer } = await import('./rendererInstall');
const { presentationRendererArtifact, rendererPlatformDirName } = await import('./rendererArtifacts');

const artifact = presentationRendererArtifact();
const scratchRoots: string[] = [];

function scratchRoot(): string {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-renderer-scratch-'));
    scratchRoots.push(root);
    return root;
}

function stageExecutable(file: string): string {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, 'soffice');
    fs.chmodSync(file, 0o755);
    return file;
}

beforeEach(() => {
    downloads.length = 0;
    goneUrls.clear();
    extractions.length = 0;
    delete process.env.ALMA_PRESENTATION_RENDERER_PATH;
    fs.rmSync(presentationRendererInstallRoot(), { recursive: true, force: true });
});

afterEach(() => {
    for (const root of scratchRoots.splice(0)) fs.rmSync(root, { recursive: true, force: true });
});

afterAll(() => {
    fs.rmSync(userDataDir, { recursive: true, force: true });
});

describe('resolvePresentationRenderer', () => {
    it('uses a still-bundled packaged runtime without downloading anything', async () => {
        const resources = scratchRoot();
        const bundled = stageExecutable(path.join(resources, 'libreoffice', artifact.executablePath));
        await expect(resolvePresentationRenderer(resources)).resolves.toBe(bundled);
        expect(downloads).toEqual([]);
    });

    it('prefers a dev vendor tree over the managed install directory', async () => {
        const developmentRoot = scratchRoot();
        const vendor = stageExecutable(
            path.join(developmentRoot, 'vendor', 'libreoffice', rendererPlatformDirName(artifact.platform, artifact.arch), artifact.executablePath)
        );
        stageExecutable(path.join(presentationRendererInstallRoot(), rendererPlatformDirName(artifact.platform, artifact.arch), artifact.executablePath));
        await expect(resolvePresentationRenderer(scratchRoot(), developmentRoot)).resolves.toBe(vendor);
        expect(downloads).toEqual([]);
    });

    it('uses an already downloaded runtime from the user data directory', async () => {
        const installed = stageExecutable(
            path.join(presentationRendererInstallRoot(), rendererPlatformDirName(artifact.platform, artifact.arch), artifact.executablePath)
        );
        await expect(resolvePresentationRenderer(scratchRoot())).resolves.toBe(installed);
        expect(downloads).toEqual([]);
    });

    it('fails loudly when ALMA_PRESENTATION_RENDERER_PATH points at nothing, instead of silently downloading 400MB', async () => {
        process.env.ALMA_PRESENTATION_RENDERER_PATH = path.join(scratchRoot(), 'missing-soffice');
        await expect(resolvePresentationRenderer(scratchRoot())).rejects.toThrow('ALMA_PRESENTATION_RENDERER_PATH');
        expect(downloads).toEqual([]);
    });

    it('answers immediately with install:false while starting the download in the background', async () => {
        await expect(resolvePresentationRenderer(scratchRoot(), undefined, { install: false })).rejects.toThrow('renderer is unavailable');
        // The caller (the PPTX preview route) is not made to wait, but the
        // download does start, so the next attempt can succeed.
        expect(downloads).toEqual([artifact.urls[0]]);
    });

    it('downloads on demand when nothing is available, and reuses the result afterwards', async () => {
        const resources = scratchRoot();
        const expected = path.join(presentationRendererInstallRoot(), rendererPlatformDirName(artifact.platform, artifact.arch), artifact.executablePath);
        await expect(resolvePresentationRenderer(resources)).resolves.toBe(expected);
        expect(downloads).toEqual([artifact.urls[0]]);
        expect(extractions).toHaveLength(1);
        // The archive is not left behind next to the extracted tree.
        expect(fs.existsSync(path.join(presentationRendererInstallRoot(), '.download', artifact.archiveName))).toBe(false);
        expect(fs.readdirSync(presentationRendererInstallRoot()).some(entry => entry.startsWith('.staging-'))).toBe(false);

        await expect(resolvePresentationRenderer(resources)).resolves.toBe(expected);
        expect(downloads).toEqual([artifact.urls[0]]);
    });

    it('moves on to the archive when the mirrored release is gone', async () => {
        goneUrls.add(artifact.urls[0]);
        const expected = path.join(presentationRendererInstallRoot(), rendererPlatformDirName(artifact.platform, artifact.arch), artifact.executablePath);
        await expect(resolvePresentationRenderer(scratchRoot())).resolves.toBe(expected);
        expect(downloads).toEqual([artifact.urls[0], artifact.urls[1]]);
    });

    it('says the download failed, and that an installed LibreOffice works, once every source is gone', async () => {
        for (const url of artifact.urls) goneUrls.add(url);
        await expect(resolvePresentationRenderer(scratchRoot())).rejects.toThrow('Could not download LibreOffice');
        await expect(resolvePresentationRenderer(scratchRoot(), undefined, { install: false })).rejects.toThrow(
            /renderer is unavailable: downloading LibreOffice failed .*HTTP 404.*libreoffice\.org/
        );
        await ensurePresentationRendererInstalled().catch(() => undefined);
    });

    it('shares one install between concurrent callers', async () => {
        const resources = scratchRoot();
        const [first, second] = await Promise.all([resolvePresentationRenderer(resources), ensurePresentationRendererInstalled()]);
        expect(first).toBe(second);
        expect(downloads).toEqual([artifact.urls[0]]);
    });
});
