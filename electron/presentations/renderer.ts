import fs from 'node:fs/promises';
import path from 'node:path';
import { randomUUID } from 'node:crypto';
import { pathToFileURL } from 'node:url';
import { spawn } from 'node:child_process';
import { createCanvas } from '@napi-rs/canvas';
import { getDocument } from 'pdfjs-dist/legacy/build/pdf.mjs';

const DEFAULT_RENDER_TIMEOUT_MS = 120_000;

function packagedRendererCandidates(resourcesPath: string): string[] {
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

function developmentRendererCandidates(developmentRoot: string): string[] {
    const root = path.join(developmentRoot, 'vendor', 'libreoffice', `${process.platform}-${process.arch}`);
    if (process.platform === 'win32') return [path.join(root, 'program', 'soffice.exe')];
    if (process.platform === 'darwin') {
        return [path.join(root, 'LibreOffice.app', 'Contents', 'MacOS', 'soffice'), path.join(root, 'program', 'soffice')];
    }
    return [path.join(root, 'program', 'soffice')];
}

export async function resolvePresentationRenderer(resourcesPath: string, developmentRoot?: string): Promise<string> {
    const explicitPath = process.env.ALMA_PRESENTATION_RENDERER_PATH;
    const candidates = explicitPath
        ? [explicitPath]
        : [...packagedRendererCandidates(resourcesPath), ...(developmentRoot ? developmentRendererCandidates(developmentRoot) : [])];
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

async function renderPdfPage(input: {
    page: Awaited<ReturnType<Awaited<ReturnType<typeof getDocument>['promise']>['getPage']>>;
    destination: string;
    width: number;
    height: number;
    timeoutMs: number;
}): Promise<void> {
    const baseViewport = input.page.getViewport({ scale: 1 });
    const scale = Math.min(input.width / baseViewport.width, input.height / baseViewport.height);
    const viewport = input.page.getViewport({ scale });
    const canvas = createCanvas(input.width, input.height);
    const context = canvas.getContext('2d');
    context.fillStyle = '#ffffff';
    context.fillRect(0, 0, input.width, input.height);
    const renderTask = input.page.render({
        canvasContext: context,
        viewport,
        transform: [1, 0, 0, 1, (input.width - viewport.width) / 2, (input.height - viewport.height) / 2],
    } as never);
    let timer: NodeJS.Timeout | undefined;
    try {
        await Promise.race([
            renderTask.promise,
            new Promise<never>((_, reject) => {
                timer = setTimeout(() => {
                    renderTask.cancel();
                    reject(new Error(`Presentation page rendering exceeded ${input.timeoutMs}ms and was terminated`));
                }, input.timeoutMs);
            }),
        ]);
        const temporary = `${input.destination}.${randomUUID()}.tmp`;
        try {
            await fs.writeFile(temporary, await canvas.encode('png'));
            await fs.rename(temporary, input.destination);
        } finally {
            await fs.rm(temporary, { force: true }).catch(() => undefined);
        }
    } finally {
        if (timer) clearTimeout(timer);
        input.page.cleanup();
    }
}

async function renderPdfToPng(input: {
    pdfData: Uint8Array;
    outputDir: string;
    slideIds: string[];
    width: number;
    height: number;
    timeoutMs: number;
    startedAt?: number;
}): Promise<string[]> {
    const startedAt = input.startedAt ?? Date.now();
    const pdf = await getDocument({ data: input.pdfData, useSystemFonts: true }).promise;
    const outputs: string[] = [];
    try {
        if (pdf.numPages !== input.slideIds.length) {
            throw new Error(`Rendered PDF contains ${pdf.numPages} page(s), but presentation state contains ${input.slideIds.length} slide(s)`);
        }
        for (let index = 0; index < input.slideIds.length; index += 1) {
            const elapsed = Date.now() - startedAt;
            const remaining = input.timeoutMs - elapsed;
            if (remaining <= 0) throw new Error(`Presentation rendering exceeded ${input.timeoutMs}ms and was terminated`);
            const page = await pdf.getPage(index + 1);
            const safeSlideId = input.slideIds[index].replace(/[^a-zA-Z0-9_-]+/g, '-');
            const destination = path.join(input.outputDir, `${String(index + 1).padStart(3, '0')}-${safeSlideId}.png`);
            await renderPdfPage({ page, destination, width: input.width, height: input.height, timeoutMs: remaining });
            outputs.push(destination);
        }
        return outputs;
    } finally {
        await pdf.destroy();
    }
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
    const pdfDir = path.join(workDir, 'pdf');
    await fs.mkdir(profileDir, { recursive: true });
    await fs.mkdir(pdfDir, { recursive: true });
    try {
        const elapsedBeforeConversion = Date.now() - startedAt;
        const conversionBudget = timeoutMs - elapsedBeforeConversion;
        if (conversionBudget <= 0) throw new Error(`Presentation rendering exceeded ${timeoutMs}ms and was terminated`);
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
                'pdf:impress_pdf_Export',
                '--outdir',
                pdfDir,
                input.presentationPath,
            ],
            conversionBudget
        );
        const pdfPath = path.join(pdfDir, `${path.basename(input.presentationPath, path.extname(input.presentationPath))}.pdf`);
        const pdfData = new Uint8Array(await fs.readFile(pdfPath));
        return await renderPdfToPng({ pdfData, outputDir: input.outputDir, slideIds: input.slideIds, width, height, timeoutMs, startedAt });
    } finally {
        await fs.rm(workDir, { recursive: true, force: true }).catch(() => undefined);
    }
}

export const presentationRendererInternals = { packagedRendererCandidates, developmentRendererCandidates, renderPdfToPng };
