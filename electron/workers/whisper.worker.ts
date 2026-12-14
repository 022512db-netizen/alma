/**
 * Whisper worker.
 *
 * `@fugood/whisper.node` loads the model inside the native `WhisperContext`
 * constructor — a synchronous read of a model that can be 1.5 GB+. Run on the
 * Electron main thread, that froze every window until the load finished (Linux
 * users hit it via the default Ctrl+Shift+V speech shortcut). The context lives
 * here instead; whisper-service.ts talks to it through messages.
 */
import { parentPort } from 'node:worker_threads';
import {
    buildTranscribeOptions,
    initWhisperWithFallback,
    type WhisperContext,
} from '../whisper-loader';

type WorkerRequest =
    | { id: number; type: 'init'; filePath: string; useGpu: boolean }
    | { id: number; type: 'transcribe'; audio: ArrayBuffer; language?: string; maxThreads?: number; prompt?: string }
    | { id: number; type: 'stop' }
    | { id: number; type: 'release' };

if (!parentPort) {
    throw new Error('whisper.worker must be run as a worker_thread');
}

let context: WhisperContext | null = null;
let loadedFilePath = '';
let stopCurrent: (() => Promise<void>) | null = null;

async function handle(req: WorkerRequest): Promise<unknown> {
    switch (req.type) {
        case 'init': {
            if (context) await context.release().catch(() => {});
            context = null;
            loadedFilePath = '';
            const initialized = await initWhisperWithFallback({ filePath: req.filePath, useGpu: req.useGpu });
            context = initialized.context;
            loadedFilePath = req.filePath;
            return { variant: initialized.variant, useGpu: initialized.useGpu };
        }
        case 'transcribe': {
            if (!context) throw new Error('Whisper not initialized. Call initialize() first.');
            const opts = buildTranscribeOptions(
                { language: req.language, maxThreads: req.maxThreads, prompt: req.prompt },
                loadedFilePath
            );
            const { stop, promise } = context.transcribeData(req.audio, opts);
            stopCurrent = stop;
            try {
                const result = await promise;
                return { result: result.result, isAborted: result.isAborted };
            } finally {
                stopCurrent = null;
            }
        }
        case 'stop':
            await stopCurrent?.();
            return null;
        case 'release':
            if (context) await context.release();
            context = null;
            loadedFilePath = '';
            return null;
    }
}

parentPort.on('message', (req: WorkerRequest) => {
    handle(req).then(
        value => parentPort!.postMessage({ id: req.id, ok: true, value }),
        err => parentPort!.postMessage({ id: req.id, ok: false, error: err instanceof Error ? err.message : String(err) })
    );
});
