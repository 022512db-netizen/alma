import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Worker } from 'node:worker_threads';
import type { PresentationMaterialExtraction } from './materialExtractor';

interface PendingExtraction {
    resolve: (value: PresentationMaterialExtraction) => void;
    reject: (error: Error) => void;
    timeout: NodeJS.Timeout;
}

const DEFAULT_EXTRACTION_TIMEOUT_MS = 120_000;
let worker: Worker | null = null;
let nextId = 1;
const pending = new Map<number, PendingExtraction>();

function workerPath(): string {
    return path.join(path.dirname(fileURLToPath(import.meta.url)), 'presentationMaterialExtractor.worker.js');
}

function rejectAll(error: Error): void {
    for (const extraction of pending.values()) {
        clearTimeout(extraction.timeout);
        extraction.reject(error);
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
        resourceLimits: { maxOldGenerationSizeMb: 512, maxYoungGenerationSizeMb: 64, stackSizeMb: 8 },
    });
    nextWorker.on('message', (message: { id: number; ok: boolean; result?: PresentationMaterialExtraction; error?: string }) => {
        const extraction = pending.get(message.id);
        if (!extraction) return;
        pending.delete(message.id);
        clearTimeout(extraction.timeout);
        if (message.ok && message.result) extraction.resolve(message.result);
        else extraction.reject(new Error(message.error || 'Presentation material extraction failed'));
    });
    nextWorker.on('error', error => stopWorker(error instanceof Error ? error : new Error(String(error))));
    nextWorker.on('exit', code => {
        if (worker === nextWorker) {
            worker = null;
            if (pending.size > 0) rejectAll(new Error(`Presentation material extractor worker exited with code ${code}`));
        }
    });
    worker = nextWorker;
    return nextWorker;
}

export function extractPresentationMaterialOffMainThread(
    input: { filePath: string; outputRoot: string },
    timeoutMs = DEFAULT_EXTRACTION_TIMEOUT_MS
): Promise<PresentationMaterialExtraction> {
    const activeWorker = ensureWorker();
    const id = nextId++;
    return new Promise((resolve, reject) => {
        const timeout = setTimeout(() => {
            stopWorker(new Error(`Presentation material extraction exceeded ${timeoutMs}ms and was terminated`));
        }, timeoutMs);
        pending.set(id, { resolve, reject, timeout });
        activeWorker.postMessage({ id, input });
    });
}

export function shutdownPresentationMaterialExtractor(): void {
    stopWorker(new Error('Presentation material extractor is shutting down'));
}
