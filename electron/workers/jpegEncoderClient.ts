/**
 * Client for the JPEG encoder worker (electron/workers/jpegEncoder.worker.ts).
 *
 * Lazily spawns ONE persistent worker_thread and serializes encode requests
 * through it. Callers (the Activity Recorder's desktopCapturer fallback) get an
 * async `encodeJpeg()` that never blocks the Electron main thread on the encode.
 *
 * If the worker can't be spawned (e.g. bundling/path issue in some packaging
 * mode), callers should fall back to the synchronous `nativeImage.toJPEG()`.
 */
import { Worker } from 'node:worker_threads';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

interface Pending {
    resolve: (buf: Buffer) => void;
    reject: (err: Error) => void;
}

let worker: Worker | null = null;
let workerBroken = false;
let nextId = 1;
const pending = new Map<number, Pending>();

function workerPath(): string {
    // The worker is emitted alongside the bundled main entry (see
    // electron.vite.config.ts main.rollupOptions.input). The main bundle is ESM,
    // so resolve relative to import.meta.url (→ out/main) rather than __dirname,
    // which is undefined in ESM. Mirrors computerUseManager's path resolution.
    const dir = path.dirname(fileURLToPath(import.meta.url));
    return path.join(dir, 'jpegEncoder.worker.js');
}

function ensureWorker(): Worker | null {
    if (workerBroken) return null;
    if (worker) return worker;
    try {
        const w = new Worker(workerPath());
        w.on('message', (msg: { id: number; ok: boolean; jpeg?: ArrayBuffer; error?: string }) => {
            const p = pending.get(msg.id);
            if (!p) return;
            pending.delete(msg.id);
            if (msg.ok && msg.jpeg) p.resolve(Buffer.from(msg.jpeg));
            else p.reject(new Error(msg.error || 'jpeg encode failed'));
        });
        w.on('error', err => {
            // Fail every in-flight request and stop using the worker.
            workerBroken = true;
            worker = null;
            const error = err instanceof Error ? err : new Error(String(err));
            for (const [, p] of pending) p.reject(error);
            pending.clear();
        });
        w.on('exit', () => {
            worker = null;
            for (const [, p] of pending) p.reject(new Error('jpeg worker exited'));
            pending.clear();
        });
        worker = w;
        return w;
    } catch {
        workerBroken = true;
        return null;
    }
}

/**
 * Encode a BGRA bitmap (from Electron `nativeImage.toBitmap()`) to JPEG off the
 * main thread. Rejects if the worker is unavailable so the caller can fall back
 * to a synchronous encode.
 */
export function encodeJpeg(bitmap: Buffer, width: number, height: number, quality: number): Promise<Buffer> {
    const w = ensureWorker();
    if (!w) return Promise.reject(new Error('jpeg worker unavailable'));
    return new Promise<Buffer>((resolve, reject) => {
        const id = nextId++;
        pending.set(id, { resolve, reject });
        // Copy into a fresh ArrayBuffer we can transfer (zero-copy hand-off).
        const ab = bitmap.buffer.slice(bitmap.byteOffset, bitmap.byteOffset + bitmap.byteLength) as ArrayBuffer;
        w.postMessage({ id, bitmap: ab, width, height, quality }, [ab]);
    });
}

export function shutdownJpegWorker(): void {
    if (worker) {
        worker.terminate().catch(() => {});
        worker = null;
    }
}
