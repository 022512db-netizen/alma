/**
 * Local embedding worker.
 *
 * Loading a @huggingface/transformers feature-extraction pipeline on the
 * Electron main thread blocked it for ~1.7 s (requiring sharp/onnxruntime
 * ~0.6 s, parsing the Unigram tokenizer ~0.4 s, creating the ONNX session
 * ~0.3 s), and each inference ran there too. The activity embedder does that
 * five minutes after every launch. The pipelines live here instead;
 * local-embedding-service.ts talks to this worker through messages.
 */
import { parentPort } from 'node:worker_threads';
import { Agent, setGlobalDispatcher } from 'undici';
import type { WorkerNetwork } from '../network';
import { createProxyDispatcher } from '../proxy-dispatcher';

type WorkerRequest =
    | { id: number; type: 'load'; hfId: string; cacheDir: string; network?: WorkerNetwork }
    | { id: number; type: 'embed'; hfId: string; text: string }
    | { id: number; type: 'unload'; hfId: string };

if (!parentPort) {
    throw new Error('embedding.worker must be run as a worker_thread');
}

/** Error prefix local-embedding-service.ts recognizes to fall back to loading on the main thread. */
const MODULE_LOAD_FAILED = 'EMBEDDING_MODULE_LOAD_FAILED';

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const extractors = new Map<string, any>();
const port = parentPort;

/**
 * This thread's fetch has its own global dispatcher, which the main thread's
 * proxy routing never reaches; a model download went straight to
 * huggingface.co past network.proxy (Discord: xiangri1124). Each load
 * brings the hop the main thread would take there.
 */
let networkKey = '';
function useNetwork(network: WorkerNetwork | undefined): void {
    if (!network) return;
    const key = JSON.stringify(network);
    if (key === networkKey) return;
    networkKey = key;
    const { proxy, ca } = network;
    setGlobalDispatcher(proxy ? createProxyDispatcher(proxy, ca) : new Agent(ca ? { connect: { ca } } : {}));
}

async function handle(req: WorkerRequest): Promise<{ value: unknown; transfer?: ArrayBuffer[] }> {
    switch (req.type) {
        case 'load': {
            if (extractors.has(req.hfId)) return { value: null };
            useNetwork(req.network);
            const { pipeline, env } = await import('@huggingface/transformers').catch(err => {
                throw new Error(`${MODULE_LOAD_FAILED}: ${err instanceof Error ? err.message : String(err)}`);
            });
            env.cacheDir = req.cacheDir;
            const extractor = await pipeline('feature-extraction', req.hfId, {
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                progress_callback: (info: any) => {
                    port.postMessage({
                        type: 'progress',
                        id: req.id,
                        info: { status: info?.status, file: info?.file, loaded: info?.loaded, total: info?.total },
                    });
                },
            });
            extractors.set(req.hfId, extractor);
            return { value: null };
        }
        case 'embed': {
            const extractor = extractors.get(req.hfId);
            if (!extractor) throw new Error(`Embedding model not loaded: ${req.hfId}`);
            const output = await extractor(req.text, { pooling: 'mean', normalize: true });
            const data = Float32Array.from(output.data as Float32Array);
            return { value: data, transfer: [data.buffer] };
        }
        case 'unload': {
            const extractor = extractors.get(req.hfId);
            extractors.delete(req.hfId);
            // Release the ONNX session deterministically instead of leaving
            // native memory to GC finalization.
            await extractor?.dispose?.();
            return { value: null };
        }
    }
}

port.on('message', (req: WorkerRequest) => {
    handle(req).then(
        ({ value, transfer }) => port.postMessage({ type: 'result', id: req.id, ok: true, value }, transfer ?? []),
        err => port.postMessage({ type: 'result', id: req.id, ok: false, error: err instanceof Error ? err.message : String(err) })
    );
});
