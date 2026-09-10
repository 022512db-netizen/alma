import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Worker } from 'node:worker_threads';

interface RenderInput {
    rendererPath: string;
    presentationPath: string;
    outputDir: string;
    slideIds: string[];
    pageIndexes?: number[];
    width?: number;
    height?: number;
    timeoutMs?: number;
    /** Cancel older queued renders from the same preview surface. */
    supersedeKey?: string;
    signal?: AbortSignal;
}

interface PendingRender {
    resolve: (images: string[]) => void;
    reject: (error: Error) => void;
    timeout: NodeJS.Timeout;
    supersedeKey?: string;
    removeAbortListener?: () => void;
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
        render.removeAbortListener?.();
        render.reject(error);
    }
    pending.clear();
}

function renderAbortError(message = 'Presentation preview was superseded'): Error {
    const error = new Error(message);
    error.name = 'AbortError';
    return error;
}

function cancelRender(activeWorker: Worker, id: number, error: Error): void {
    const render = pending.get(id);
    if (!render) return;
    pending.delete(id);
    clearTimeout(render.timeout);
    render.removeAbortListener?.();
    render.reject(error);
    activeWorker.postMessage({ type: 'cancel', id });
}

function stopWorker(error?: Error): void {
    const activeWorker = worker;
    worker = null;
    if (error) rejectAll(error);
    if (activeWorker) {
        const force = setTimeout(() => activeWorker.terminate().catch(() => undefined), 1_000);
        force.unref?.();
        activeWorker.once('message', (message: { type?: string }) => {
            if (message?.type !== 'shutdown-complete') return;
            clearTimeout(force);
            activeWorker.terminate().catch(() => undefined);
        });
        activeWorker.postMessage({ type: 'shutdown' });
    }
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
    nextWorker.on('message', (message: { id?: number; ok?: boolean; images?: string[]; error?: string; type?: string }) => {
        if (message.type === 'shutdown-complete' || message.id === undefined) return;
        const render = pending.get(message.id);
        if (!render) return;
        pending.delete(message.id);
        clearTimeout(render.timeout);
        render.removeAbortListener?.();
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
    if (input.supersedeKey) {
        for (const [pendingId, render] of pending) {
            if (render.supersedeKey === input.supersedeKey) cancelRender(activeWorker, pendingId, renderAbortError());
        }
    }
    const id = nextId++;
    const workerTimeout = Math.max(input.timeoutMs ?? 120_000, DEFAULT_RENDER_WORKER_TIMEOUT_MS);
    const { signal, supersedeKey, ...workerInput } = input;
    return new Promise<string[]>((resolve, reject) => {
        if (signal?.aborted) {
            reject(renderAbortError('Presentation preview was cancelled'));
            return;
        }
        const timeout = setTimeout(() => {
            stopWorker(new Error(`Presentation renderer worker exceeded ${workerTimeout}ms and was terminated`));
        }, workerTimeout);
        const abort = () => cancelRender(activeWorker, id, renderAbortError('Presentation preview was cancelled'));
        signal?.addEventListener('abort', abort, { once: true });
        pending.set(id, {
            resolve,
            reject,
            timeout,
            supersedeKey,
            removeAbortListener: signal ? () => signal.removeEventListener('abort', abort) : undefined,
        });
        activeWorker.postMessage({ id, input: workerInput });
    });
}

export function shutdownPresentationRenderer(): void {
    stopWorker(new Error('Presentation renderer is shutting down'));
}
