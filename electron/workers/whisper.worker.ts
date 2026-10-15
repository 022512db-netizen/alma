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

interface NativeWhisperContext {
    transcribeData(
        audioData: ArrayBuffer,
        options?: { language?: string; maxThreads?: number }
    ): {
        stop: () => Promise<void>;
        promise: Promise<{ result: string; isAborted: boolean }>;
    };
    release(): Promise<void>;
}

type WorkerRequest =
    | { id: number; type: 'init'; filePath: string; useGpu: boolean }
    | { id: number; type: 'transcribe'; audio: ArrayBuffer; language?: string; maxThreads?: number }
    | { id: number; type: 'stop' }
    | { id: number; type: 'release' };

if (!parentPort) {
    throw new Error('whisper.worker must be run as a worker_thread');
}

/** Error prefix whisper-service.ts recognizes to fall back to loading on the main thread. */
const MODULE_LOAD_FAILED = 'WHISPER_MODULE_LOAD_FAILED';

let context: NativeWhisperContext | null = null;
let stopCurrent: (() => Promise<void>) | null = null;

async function handle(req: WorkerRequest): Promise<unknown> {
    switch (req.type) {
        case 'init': {
            const whisperModule = await import('@fugood/whisper.node').catch(err => {
                throw new Error(`${MODULE_LOAD_FAILED}: ${err instanceof Error ? err.message : String(err)}`);
            });
            const initWhisper = whisperModule.initWhisper || whisperModule.default?.initWhisper;
            if (!initWhisper) throw new Error('initWhisper function not found in whisper module');
            if (context) await context.release().catch(() => {});
            context = null;
            context = (await initWhisper({ filePath: req.filePath, useGpu: req.useGpu })) as unknown as NativeWhisperContext;
            return null;
        }
        case 'transcribe': {
            if (!context) throw new Error('Whisper not initialized. Call initialize() first.');
            const { stop, promise } = context.transcribeData(req.audio, { language: req.language, maxThreads: req.maxThreads });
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
            return null;
    }
}

parentPort.on('message', (req: WorkerRequest) => {
    handle(req).then(
        value => parentPort!.postMessage({ id: req.id, ok: true, value }),
        err => parentPort!.postMessage({ id: req.id, ok: false, error: err instanceof Error ? err.message : String(err) })
    );
});
