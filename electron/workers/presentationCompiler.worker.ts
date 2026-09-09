import { parentPort } from 'node:worker_threads';
import { compilePresentation } from '../presentations/compiler';
import { presentationSchema } from '../presentations/schema';

interface CompileRequest {
    id: number;
    spec: unknown;
    targetPath: string;
}

interface CompileResponse {
    id: number;
    ok: boolean;
    error?: string;
}

if (!parentPort) throw new Error('presentationCompiler.worker must run in a worker thread');

let queue = Promise.resolve();

parentPort.on('message', (request: CompileRequest) => {
    queue = queue.then(async () => {
        const response: CompileResponse = { id: request.id, ok: false };
        try {
            const spec = presentationSchema.parse(request.spec);
            await compilePresentation(spec, request.targetPath);
            response.ok = true;
        } catch (error) {
            response.error = error instanceof Error ? error.message : String(error);
        }
        parentPort?.postMessage(response);
    });
});
