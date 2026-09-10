import { parentPort } from 'node:worker_threads';
import { renderPresentationToPng, shutdownResidentPresentationRenderer } from '../presentations/renderer';

interface RenderRequest {
    id: number;
    input: Parameters<typeof renderPresentationToPng>[0];
}

interface RenderResponse {
    id: number;
    ok: boolean;
    images?: string[];
    error?: string;
}

interface CancelRequest {
    type: 'cancel';
    id: number;
}

if (!parentPort) throw new Error('presentationRenderer.worker must run in a worker thread');

let queue = Promise.resolve();
const cancelled = new Set<number>();
let activeRender: { id: number; controller: AbortController } | null = null;

parentPort.on('message', (request: RenderRequest | CancelRequest | { type: 'shutdown' }) => {
    if ('type' in request && request.type === 'shutdown') {
        void shutdownResidentPresentationRenderer().finally(() => parentPort?.postMessage({ type: 'shutdown-complete' }));
        return;
    }
    if ('type' in request && request.type === 'cancel') {
        cancelled.add(request.id);
        if (activeRender?.id === request.id) activeRender.controller.abort();
        return;
    }
    queue = queue.then(async () => {
        if (cancelled.delete(request.id)) return;
        const response: RenderResponse = { id: request.id, ok: false };
        const controller = new AbortController();
        activeRender = { id: request.id, controller };
        try {
            response.images = await renderPresentationToPng({ ...request.input, signal: controller.signal });
            response.ok = true;
        } catch (error) {
            response.error = error instanceof Error ? error.message : String(error);
        } finally {
            if (activeRender?.id === request.id) activeRender = null;
        }
        if (!cancelled.delete(request.id)) parentPort?.postMessage(response);
    });
});

parentPort.on('close', () => void shutdownResidentPresentationRenderer());
