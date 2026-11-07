import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('electron', () => ({
    app: { getPath: () => '/tmp/alma-embed-test' },
}));

const pipelineMock = vi.fn();
const disposeCalls: string[] = [];

vi.mock('@huggingface/transformers', () => ({
    env: {},
    pipeline: (...args: unknown[]) => pipelineMock(...args),
}));

import { LocalEmbeddingService, AVAILABLE_LOCAL_MODELS } from './local-embedding-service';

function makeExtractor(hfId: string) {
    const fn = vi.fn(async () => ({ data: new Float32Array([0.1, 0.2]) })) as unknown as {
        (text: string, opts: unknown): Promise<{ data: Float32Array }>;
        dispose: () => Promise<void>;
    };
    (fn as unknown as Record<string, unknown>).dispose = vi.fn(async () => {
        disposeCalls.push(hfId);
    });
    return fn;
}

describe('LocalEmbeddingService model cache', () => {
    beforeEach(() => {
        pipelineMock.mockReset();
        disposeCalls.length = 0;
        pipelineMock.mockImplementation(async (_task: string, hfId: string) => makeExtractor(hfId));
    });

    it('alternating between two models loads each pipeline exactly once', async () => {
        const svc = new LocalEmbeddingService({ inProcess: true });
        const [a, b] = AVAILABLE_LOCAL_MODELS;

        // The regression this guards: a single-slot cache rebuilt the pipeline
        // (tokenizer + ONNX session) on EVERY alternation between the activity
        // embedder's model and the memory service's model — the 1.1GB
        // main-process memory profile was dominated by those rebuilds.
        for (let i = 0; i < 4; i++) {
            await svc.generateEmbedding('hello', a.id);
            await svc.generateEmbedding('world', b.id);
        }

        expect(pipelineMock).toHaveBeenCalledTimes(2);
        expect(disposeCalls).toEqual([]);
        expect(svc.isReady()).toBe(true);
    });

    it('loading a third model evicts and DISPOSES the least-recently-used one', async () => {
        const svc = new LocalEmbeddingService({ inProcess: true });
        const [a, b, c] = AVAILABLE_LOCAL_MODELS;

        await svc.generateEmbedding('x', a.id);
        await svc.generateEmbedding('x', b.id);
        // Touch A so B becomes the LRU entry.
        await svc.generateEmbedding('x', a.id);
        await svc.generateEmbedding('x', c.id);

        expect(pipelineMock).toHaveBeenCalledTimes(3);
        expect(disposeCalls).toEqual([b.huggingfaceId]);

        // Coming back to the evicted model reloads it (and evicts the next LRU).
        await svc.generateEmbedding('x', b.id);
        expect(pipelineMock).toHaveBeenCalledTimes(4);
    });

    it('deduplicates concurrent loads of the same model', async () => {
        const svc = new LocalEmbeddingService({ inProcess: true });
        const [a] = AVAILABLE_LOCAL_MODELS;

        await Promise.all([svc.generateEmbedding('1', a.id), svc.generateEmbedding('2', a.id), svc.generateEmbedding('3', a.id)]);

        expect(pipelineMock).toHaveBeenCalledTimes(1);
    });

    it('unloads an idle model after 3 minutes and reloads it on the next use', async () => {
        vi.useFakeTimers();
        try {
            const svc = new LocalEmbeddingService({ inProcess: true });
            const [a] = AVAILABLE_LOCAL_MODELS;

            await svc.generateEmbedding('x', a.id);
            expect(svc.isReady()).toBe(true);

            // Used again within the window: stays loaded.
            await vi.advanceTimersByTimeAsync(2 * 60_000);
            await svc.generateEmbedding('x', a.id);
            await vi.advanceTimersByTimeAsync(2 * 60_000);
            expect(disposeCalls).toEqual([]);

            // Idle past the window: disposed, so its ~0.5-1 GB is released.
            await vi.advanceTimersByTimeAsync(2 * 60_000);
            expect(disposeCalls).toEqual([a.huggingfaceId]);
            expect(svc.isReady()).toBe(false);

            await svc.generateEmbedding('x', a.id);
            expect(pipelineMock).toHaveBeenCalledTimes(2);
            expect(svc.isReady()).toBe(true);
        } finally {
            vi.useRealTimers();
        }
    });
});
