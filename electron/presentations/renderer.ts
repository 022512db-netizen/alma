import fs from 'node:fs/promises';
import path from 'node:path';
import { randomUUID } from 'node:crypto';
import { pathToFileURL } from 'node:url';
import { spawn } from 'node:child_process';

const DEFAULT_RENDER_TIMEOUT_MS = 120_000;

function rendererCandidates(resourcesPath: string): string[] {
    if (process.platform === 'win32') {
        return [path.join(resourcesPath, 'libreoffice', 'program', 'soffice.exe')];
    }
    if (process.platform === 'darwin') {
        return [
            path.join(resourcesPath, 'libreoffice', 'LibreOffice.app', 'Contents', 'MacOS', 'soffice'),
            path.join(resourcesPath, 'libreoffice', 'program', 'soffice'),
        ];
    }
    return [path.join(resourcesPath, 'libreoffice', 'program', 'soffice')];
}

export async function resolvePresentationRenderer(resourcesPath: string): Promise<string> {
    const explicitPath = process.env.ALMA_PRESENTATION_RENDERER_PATH;
    const candidates = explicitPath ? [explicitPath] : rendererCandidates(resourcesPath);
    for (const candidate of candidates) {
        try {
            await fs.access(candidate);
            return candidate;
        } catch {
            // Try the next packaged location.
        }
    }
    throw new Error(
        'The bundled presentation renderer is unavailable. Install the Alma LibreOffice runtime bundle or set ALMA_PRESENTATION_RENDERER_PATH for development.'
    );
}

function runWithTimeout(command: string, args: string[], timeoutMs: number): Promise<{ stdout: string; stderr: string }> {
    return new Promise((resolve, reject) => {
        const child = spawn(command, args, { stdio: ['ignore', 'pipe', 'pipe'], windowsHide: true });
        let stdout = '';
        let stderr = '';
        let settled = false;

        const timer = setTimeout(() => {
            if (settled) return;
            settled = true;
            child.kill('SIGKILL');
            reject(new Error(`Presentation rendering exceeded ${timeoutMs}ms and was terminated`));
        }, timeoutMs);

        child.stdout.on('data', chunk => {
            stdout += chunk.toString();
        });
        child.stderr.on('data', chunk => {
            stderr += chunk.toString();
        });
        child.on('error', error => {
            if (settled) return;
            settled = true;
            clearTimeout(timer);
            reject(error);
        });
        child.on('close', code => {
            if (settled) return;
            settled = true;
            clearTimeout(timer);
            if (code === 0) resolve({ stdout, stderr });
            else reject(new Error(`Presentation renderer exited with code ${code}: ${stderr || stdout}`));
        });
    });
}

function pngExportFilter(pageNumber: number, width: number, height: number): string {
    const options = JSON.stringify({
        PixelWidth: { type: 'long', value: String(width) },
        PixelHeight: { type: 'long', value: String(height) },
        PageNumber: { type: 'long', value: String(pageNumber) },
        AntiAliasing: { type: 'boolean', value: 'true' },
    });
    return `png:impress_png_Export:${options}`;
}

export async function renderPresentationToPng(input: {
    rendererPath: string;
    presentationPath: string;
    outputDir: string;
    slideIds: string[];
    width?: number;
    height?: number;
    timeoutMs?: number;
}): Promise<string[]> {
    const width = input.width ?? 1600;
    const height = input.height ?? 900;
    const timeoutMs = input.timeoutMs ?? DEFAULT_RENDER_TIMEOUT_MS;
    const startedAt = Date.now();
    await fs.mkdir(input.outputDir, { recursive: true });
    const workDir = path.join(input.outputDir, `.render-${randomUUID()}`);
    const profileDir = path.join(workDir, 'profile');
    await fs.mkdir(profileDir, { recursive: true });
    const outputs: string[] = [];

    try {
        for (let index = 0; index < input.slideIds.length; index += 1) {
            const elapsed = Date.now() - startedAt;
            const remaining = timeoutMs - elapsed;
            if (remaining <= 0) throw new Error(`Presentation rendering exceeded ${timeoutMs}ms and was terminated`);
            const pageDir = path.join(workDir, `page-${index + 1}`);
            await fs.mkdir(pageDir, { recursive: true });
            await runWithTimeout(
                input.rendererPath,
                [
                    '--headless',
                    '--nologo',
                    '--nodefault',
                    '--nolockcheck',
                    '--nofirststartwizard',
                    `-env:UserInstallation=${pathToFileURL(profileDir).href}`,
                    '--convert-to',
                    pngExportFilter(index, width, height),
                    '--outdir',
                    pageDir,
                    input.presentationPath,
                ],
                remaining
            );

            const generated = path.join(pageDir, `${path.basename(input.presentationPath, path.extname(input.presentationPath))}.png`);
            await fs.access(generated);
            const safeSlideId = input.slideIds[index].replace(/[^a-zA-Z0-9_-]+/g, '-');
            const destination = path.join(input.outputDir, `${String(index + 1).padStart(3, '0')}-${safeSlideId}.png`);
            await fs.rename(generated, destination);
            outputs.push(destination);
        }
        return outputs;
    } finally {
        await fs.rm(workDir, { recursive: true, force: true }).catch(() => undefined);
    }
}

export const presentationRendererInternals = { pngExportFilter, rendererCandidates };
