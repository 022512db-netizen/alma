/**
 * Rasterize a PPTX via LibreOffice. This module runs inside a worker thread
 * (workers/presentationRenderer.worker.ts), where `electron` is unavailable —
 * so locating (and on-demand installing) the renderer lives in
 * rendererInstall.ts and the executable path arrives as an input.
 */

import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { randomUUID } from 'node:crypto';
import { pathToFileURL } from 'node:url';
import { spawn } from 'node:child_process';
import type { ChildProcess } from 'node:child_process';
import type { getDocument } from 'pdfjs-dist/legacy/build/pdf.mjs';
import { loadPdfjs } from './pdfjs';

const DEFAULT_RENDER_TIMEOUT_MS = 120_000;
const RESIDENT_RENDERER_STARTUP_MS = 1_000;
const RESIDENT_RENDERER_IDLE_MS = 60_000;

let residentRenderer: {
    rendererPath: string;
    profileDir: string;
    pipeName: string;
    readyAt: number;
    child: ChildProcess;
} | null = null;
let residentRendererIdleTimer: NodeJS.Timeout | undefined;

function clearResidentRendererIdleTimer(): void {
    if (residentRendererIdleTimer) clearTimeout(residentRendererIdleTimer);
    residentRendererIdleTimer = undefined;
}

export async function shutdownResidentPresentationRenderer(): Promise<void> {
    clearResidentRendererIdleTimer();
    const resident = residentRenderer;
    residentRenderer = null;
    if (!resident) return;
    if (resident.child.exitCode === null && resident.child.signalCode === null) resident.child.kill('SIGTERM');
    await fs.rm(resident.profileDir, { recursive: true, force: true }).catch(() => undefined);
}

function scheduleResidentRendererShutdown(): void {
    clearResidentRendererIdleTimer();
    residentRendererIdleTimer = setTimeout(() => void shutdownResidentPresentationRenderer(), RESIDENT_RENDERER_IDLE_MS);
    residentRendererIdleTimer.unref?.();
}

async function waitUntilResidentRendererIsWarm(resident: NonNullable<typeof residentRenderer>): Promise<void> {
    const remaining = resident.readyAt - Date.now();
    if (remaining > 0) await new Promise(resolve => setTimeout(resolve, remaining));
    if (resident.child.exitCode !== null || resident.child.signalCode !== null) {
        throw new Error('Resident presentation renderer exited while warming');
    }
}

async function ensureResidentRenderer(rendererPath: string): Promise<NonNullable<typeof residentRenderer>> {
    if (residentRenderer?.rendererPath === rendererPath && residentRenderer.child.exitCode === null && residentRenderer.child.signalCode === null) {
        scheduleResidentRendererShutdown();
        await waitUntilResidentRendererIsWarm(residentRenderer);
        return residentRenderer;
    }
    await shutdownResidentPresentationRenderer();
    const profileDir = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-presentation-renderer-'));
    const pipeName = `alma-presentation-${process.pid}-${randomUUID()}`;
    const child = spawn(
        rendererPath,
        [
            '--headless',
            '--nologo',
            '--nodefault',
            '--nolockcheck',
            '--nofirststartwizard',
            `--accept=pipe,name=${pipeName};urp;StarOffice.ComponentContext`,
            `-env:UserInstallation=${pathToFileURL(profileDir).href}`,
        ],
        { stdio: 'ignore', windowsHide: true }
    );
    residentRenderer = { rendererPath, profileDir, pipeName, readyAt: Date.now() + RESIDENT_RENDERER_STARTUP_MS, child };
    await new Promise<void>((resolve, reject) => {
        const timer = setTimeout(() => {
            cleanup();
            resolve();
        }, RESIDENT_RENDERER_STARTUP_MS);
        const failed = (error: Error) => {
            clearTimeout(timer);
            cleanup();
            reject(error);
        };
        const exited = (code: number | null, signal: NodeJS.Signals | null) =>
            failed(new Error(`Resident presentation renderer exited during startup (${code ?? signal ?? 'unknown'})`));
        const cleanup = () => {
            child.off('error', failed);
            child.off('exit', exited);
        };
        child.once('error', failed);
        child.once('exit', exited);
    });
    scheduleResidentRendererShutdown();
    await waitUntilResidentRendererIsWarm(residentRenderer);
    return residentRenderer;
}

process.once('exit', () => {
    if (residentRenderer?.child.exitCode === null && residentRenderer.child.signalCode === null) residentRenderer.child.kill('SIGKILL');
});

function presentationRenderAbortError(): Error {
    const error = new Error('Presentation rendering was cancelled');
    error.name = 'AbortError';
    return error;
}

function runWithTimeout(command: string, args: string[], timeoutMs: number, signal?: AbortSignal): Promise<{ stdout: string; stderr: string }> {
    return new Promise((resolve, reject) => {
        if (signal?.aborted) {
            reject(presentationRenderAbortError());
            return;
        }
        const child = spawn(command, args, { stdio: ['ignore', 'pipe', 'pipe'], windowsHide: true });
        let stdout = '';
        let stderr = '';
        let settled = false;

        const cleanup = () => {
            clearTimeout(timer);
            signal?.removeEventListener('abort', abort);
        };
        const abort = () => {
            if (settled) return;
            settled = true;
            child.kill('SIGKILL');
            cleanup();
            reject(presentationRenderAbortError());
        };

        const timer = setTimeout(() => {
            if (settled) return;
            settled = true;
            child.kill('SIGKILL');
            cleanup();
            reject(new Error(`Presentation rendering exceeded ${timeoutMs}ms and was terminated`));
        }, timeoutMs);
        signal?.addEventListener('abort', abort, { once: true });

        child.stdout.on('data', chunk => {
            stdout += chunk.toString();
        });
        child.stderr.on('data', chunk => {
            stderr += chunk.toString();
        });
        child.on('error', error => {
            if (settled) return;
            settled = true;
            cleanup();
            reject(error);
        });
        child.on('close', code => {
            if (settled) return;
            settled = true;
            cleanup();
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
    signal?: AbortSignal;
}): Promise<void> {
    const baseViewport = input.page.getViewport({ scale: 1 });
    const scale = Math.min(input.width / baseViewport.width, input.height / baseViewport.height);
    const viewport = input.page.getViewport({ scale });
    const { createCanvas } = await import('@napi-rs/canvas'); // Skia only when a slide renders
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
    let rejectAborted: ((error: Error) => void) | undefined;
    const abort = () => {
        renderTask.cancel();
        rejectAborted?.(presentationRenderAbortError());
    };
    try {
        input.signal?.throwIfAborted();
        input.signal?.addEventListener('abort', abort, { once: true });
        await Promise.race([
            renderTask.promise,
            new Promise<never>((_, reject) => {
                rejectAborted = reject;
            }),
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
        input.signal?.removeEventListener('abort', abort);
        input.page.cleanup();
    }
}

async function renderPdfToPng(input: {
    pdfData: Uint8Array;
    outputDir: string;
    slideIds: string[];
    pageIndexes?: number[];
    width: number;
    height: number;
    timeoutMs: number;
    startedAt?: number;
    signal?: AbortSignal;
}): Promise<string[]> {
    const startedAt = input.startedAt ?? Date.now();
    const pdfjs = await loadPdfjs();
    const pdf = await pdfjs.getDocument({ data: input.pdfData, useSystemFonts: true }).promise;
    const outputs: string[] = [];
    try {
        if (pdf.numPages !== input.slideIds.length) {
            throw new Error(`Rendered PDF contains ${pdf.numPages} page(s), but presentation state contains ${input.slideIds.length} slide(s)`);
        }
        const pageIndexes = input.pageIndexes ?? input.slideIds.map((_, index) => index);
        if (pageIndexes.some(index => !Number.isInteger(index) || index < 0 || index >= input.slideIds.length)) {
            throw new Error('Presentation page selection contains an invalid slide index');
        }
        for (const index of pageIndexes) {
            input.signal?.throwIfAborted();
            const elapsed = Date.now() - startedAt;
            const remaining = input.timeoutMs - elapsed;
            if (remaining <= 0) throw new Error(`Presentation rendering exceeded ${input.timeoutMs}ms and was terminated`);
            const page = await pdf.getPage(index + 1);
            const safeSlideId = input.slideIds[index].replace(/[^a-zA-Z0-9_-]+/g, '-');
            const destination = path.join(input.outputDir, `${String(index + 1).padStart(3, '0')}-${safeSlideId}.png`);
            await renderPdfPage({ page, destination, width: input.width, height: input.height, timeoutMs: remaining, signal: input.signal });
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
    pageIndexes?: number[];
    width?: number;
    height?: number;
    timeoutMs?: number;
    signal?: AbortSignal;
}): Promise<string[]> {
    const width = input.width ?? 1600;
    const height = input.height ?? 900;
    const timeoutMs = input.timeoutMs ?? DEFAULT_RENDER_TIMEOUT_MS;
    const startedAt = Date.now();
    input.signal?.throwIfAborted();
    await fs.mkdir(input.outputDir, { recursive: true });
    const workDir = path.join(input.outputDir, `.render-${randomUUID()}`);
    const pdfDir = path.join(workDir, 'pdf');
    const pdfPath = path.join(pdfDir, `${path.basename(input.presentationPath, path.extname(input.presentationPath))}.pdf`);
    await fs.mkdir(pdfDir, { recursive: true });
    try {
        const resident = await ensureResidentRenderer(input.rendererPath);
        input.signal?.throwIfAborted();
        const elapsedBeforeConversion = Date.now() - startedAt;
        const conversionBudget = timeoutMs - elapsedBeforeConversion;
        if (conversionBudget <= 0) throw new Error(`Presentation rendering exceeded ${timeoutMs}ms and was terminated`);
        try {
            await runWithTimeout(
                input.rendererPath,
                [
                    '--headless',
                    '--nologo',
                    '--nodefault',
                    '--nolockcheck',
                    '--nofirststartwizard',
                    `-env:UserInstallation=${pathToFileURL(resident.profileDir).href}`,
                    '--convert-to',
                    'pdf:impress_pdf_Export',
                    '--outdir',
                    pdfDir,
                    input.presentationPath,
                ],
                conversionBudget,
                input.signal
            );
            // The command-line conversion consumes the warmed instance. Start
            // another one now so agent think/compile time hides the next cold
            // start instead of making the user wait for it.
            await shutdownResidentPresentationRenderer();
            void ensureResidentRenderer(input.rendererPath).catch(() => undefined);
        } catch (error) {
            await shutdownResidentPresentationRenderer();
            throw error;
        }
        const pdfData = new Uint8Array(await fs.readFile(pdfPath));
        return await renderPdfToPng({
            pdfData,
            outputDir: input.outputDir,
            slideIds: input.slideIds,
            pageIndexes: input.pageIndexes,
            width,
            height,
            timeoutMs,
            startedAt,
            signal: input.signal,
        });
    } finally {
        await fs.rm(workDir, { recursive: true, force: true }).catch(() => undefined);
    }
}

export const presentationRendererInternals = { renderPdfToPng };
