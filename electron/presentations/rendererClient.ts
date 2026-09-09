import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Worker } from 'node:worker_threads';

interface RenderInput {
    rendererPath: string;
    presentationPath: string;
    outputDir: string;
    slideIds: string[];
    width?: number;
    height?: number;
    timeoutMs?: number;
}

interface PendingRender {
    resolve: (images: string[]) => void;
    reject: (error: Error) => void;
    timeout: NodeJS.Timeout;
}

const DEFAULT_RENDER_WORKER_TIMEOUT_MS = 150_000;
let worker: Worker | null = null;
let nextId = 1;
const pending = new Map<number, PendingRender>();

function workerPath(): string {
    return path.join(path.dirname(fileURLToPath(import.meta.url)), 'presentationRenderer.worker.js');
}

function rejectAll(error: Error): void {
    for (const render of pending.values()) {
        clearTimeout(render.timeout);
        render.reject(error);
    }
    pending.clear();
}

function stopWorker(error?: Error): void {
    const activeWorker = worker;
    worker = null;
    if (error) rejectAll(error);
    if (activeWorker) activeWorker.terminate().catch(() => undefined);
}

function ensureWorker(): Worker {
    if (worker) return worker;
    const nextWorker = new Worker(workerPath(), {
        resourceLimits: {
            maxOldGenerationSizeMb: 768,
            maxYoungGenerationSizeMb: 64,
            stackSizeMb: 8,
        },
    });
    nextWorker.on('message', (message: { id: number; ok: boolean; images?: string[]; error?: string }) => {
        const render = pending.get(message.id);
        if (!render) return;
        pending.delete(message.id);
        clearTimeout(render.timeout);
        if (message.ok && message.images) render.resolve(message.images);
        else render.reject(new Error(message.error || 'Presentation rendering failed'));
    });
    nextWorker.on('error', error => stopWorker(error instanceof Error ? error : new Error(String(error))));
    nextWorker.on('exit', code => {
        if (worker === nextWorker) {
            worker = null;
            if (pending.size > 0) rejectAll(new Error(`Presentation renderer worker exited with code ${code}`));
        }
    });
    worker = nextWorker;
    return nextWorker;
}

export function renderPresentationOffMainThread(input: RenderInput): Promise<string[]> {
    const activeWorker = ensureWorker();
    const id = nextId++;
    const workerTimeout = Math.max(input.timeoutMs ?? 120_000, DEFAULT_RENDER_WORKER_TIMEOUT_MS);
    return new Promise<string[]>((resolve, reject) => {
        const timeout = setTimeout(() => {
            stopWorker(new Error(`Presentation renderer worker exceeded ${workerTimeout}ms and was terminated`));
        }, workerTimeout);
        pending.set(id, { resolve, reject, timeout });
        activeWorker.postMessage({ id, input });
    });
}

export function shutdownPresentationRenderer(): void {
    stopWorker(new Error('Presentation renderer is shutting down'));
}
