import { parentPort } from 'node:worker_threads';
import { renderPresentationToPng } from '../presentations/renderer';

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

if (!parentPort) throw new Error('presentationRenderer.worker must run in a worker thread');

let queue = Promise.resolve();

parentPort.on('message', (request: RenderRequest) => {
    queue = queue.then(async () => {
        const response: RenderResponse = { id: request.id, ok: false };
        try {
            response.images = await renderPresentationToPng(request.input);
            response.ok = true;
        } catch (error) {
            response.error = error instanceof Error ? error.message : String(error);
        }
        parentPort?.postMessage(response);
    });
});
