import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Worker } from 'node:worker_threads';
import type { PresentationSpec } from './schema';

interface PendingCompile {
    resolve: () => void;
    reject: (error: Error) => void;
    timeout: NodeJS.Timeout;
}

const DEFAULT_COMPILE_TIMEOUT_MS = 120_000;
let worker: Worker | null = null;
let nextId = 1;
const pending = new Map<number, PendingCompile>();

function workerPath(): string {
    return path.join(path.dirname(fileURLToPath(import.meta.url)), 'presentationCompiler.worker.js');
}

function rejectAll(error: Error): void {
    for (const [, compile] of pending) {
        clearTimeout(compile.timeout);
        compile.reject(error);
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
            maxOldGenerationSizeMb: 512,
            maxYoungGenerationSizeMb: 64,
            stackSizeMb: 8,
        },
    });
    nextWorker.on('message', (message: { id: number; ok: boolean; error?: string }) => {
        const compile = pending.get(message.id);
        if (!compile) return;
        pending.delete(message.id);
        clearTimeout(compile.timeout);
        if (message.ok) compile.resolve();
        else compile.reject(new Error(message.error || 'Presentation compilation failed'));
    });
    nextWorker.on('error', error => stopWorker(error instanceof Error ? error : new Error(String(error))));
    nextWorker.on('exit', code => {
        if (worker === nextWorker) {
            worker = null;
            if (pending.size > 0) rejectAll(new Error(`Presentation compiler worker exited with code ${code}`));
        }
    });
    worker = nextWorker;
    return nextWorker;
}

export function compilePresentationOffMainThread(spec: PresentationSpec, targetPath: string, timeoutMs = DEFAULT_COMPILE_TIMEOUT_MS): Promise<void> {
    const activeWorker = ensureWorker();
    const id = nextId++;
    return new Promise<void>((resolve, reject) => {
        const timeout = setTimeout(() => {
            stopWorker(new Error(`Presentation compilation exceeded ${timeoutMs}ms and was terminated`));
        }, timeoutMs);
        pending.set(id, { resolve, reject, timeout });
        activeWorker.postMessage({ id, spec, targetPath });
    });
}

export function shutdownPresentationCompiler(): void {
    stopWorker(new Error('Presentation compiler is shutting down'));
}
