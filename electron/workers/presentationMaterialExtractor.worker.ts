import { parentPort } from 'node:worker_threads';
import { extractPresentationMaterial, type PresentationMaterialExtraction } from '../presentations/materialExtractor';

interface ExtractionRequest {
    id: number;
    input: { filePath: string; outputRoot: string };
}

interface ExtractionResponse {
    id: number;
    ok: boolean;
    result?: PresentationMaterialExtraction;
    error?: string;
}

if (!parentPort) throw new Error('presentationMaterialExtractor.worker must run in a worker thread');

let queue = Promise.resolve();

parentPort.on('message', (request: ExtractionRequest) => {
    queue = queue.then(async () => {
        const response: ExtractionResponse = { id: request.id, ok: false };
        try {
            response.result = await extractPresentationMaterial(request.input);
            response.ok = true;
        } catch (error) {
            response.error = error instanceof Error ? error.message : String(error);
        }
        parentPort?.postMessage(response);
    });
});
