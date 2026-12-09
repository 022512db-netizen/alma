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
import v8 from 'node:v8';
import vm from 'node:vm';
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

/**
 * The 8-bit weights (onnx/model_quantized.onnx), the size the model list
 * shows. Without a dtype, transformers.js on CPU loads fp32: a 470 MB
 * model.onnx for a model listed at ~118 MB (Discord: tangcuyu). Kept in
 * step with local-embedding-service.ts.
 */
const EMBEDDING_DTYPE = 'q8';

/** Error prefix local-embedding-service.ts recognizes to fall back to loading on the main thread. */
const MODULE_LOAD_FAILED = 'EMBEDDING_MODULE_LOAD_FAILED';

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const extractors = new Map<string, any>();

/**
 * On Linux the worker outlives its models (local-embedding-service.ts's
 * idle() keeps it for sharp's libvips), and an unloaded model's tokenizer
 * and buffers sat in its heap until some later GC: ~170 MiB of heap and
 * ~450 MiB external memory a GC gave back at once (Discord: tangcuyu). The
 * last unload collects them right away.
 */
let gc: (() => void) | null | undefined;
function collectGarbage(): void {
    if (gc === undefined) {
        try {
            v8.setFlagsFromString('--expose-gc');
            gc = vm.runInNewContext('gc') as () => void;
        } catch {
            gc = null;
        }
    }
    try {
        gc?.();
    } catch {
        // best effort
    }
}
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
                dtype: EMBEDDING_DTYPE,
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
            if (extractors.size === 0) collectGarbage();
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
