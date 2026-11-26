/**
 * The worker threads alma-server starts from beside its bundle:
 * `new Worker(path.join(path.dirname(fileURLToPath(import.meta.url)), '<name>.worker.js'))`.
 *
 * scripts/build-server.ts builds each electron/workers/<name>.worker.ts into
 * bin/<name>.worker.js; scripts/build-server-package.ts and the native
 * packager (desktop-native/cmd/almapack/stage.go, which reads this file)
 * copy them beside lib/server.mjs. One left out fails only when the server
 * reaches it ("Cannot find module …/lib/<name>.worker.js"), so
 * stage_workers_test.go fails when electron/ starts a worker not listed here.
 */
export interface ServerWorker {
    /** Where build-server.ts writes it; the entry is electron/workers/<same name>.ts. */
    outfile: string;
    /** Left to Node to resolve from lib/node_modules (native addons, heavy optional deps). */
    external: string[];
}

export const SERVER_WORKERS: ServerWorker[] = [
    // Whole-table message scans (server.ts scanMessagesOffThread); falls back to the main thread.
    { outfile: 'bin/messageScan.worker.js', external: ['better-sqlite3'] },
    // Local embedding models (local-embedding-service.ts); falls back to the main thread.
    { outfile: 'bin/embedding.worker.js', external: ['@huggingface/transformers', 'onnxruntime-node', 'onnxruntime-common', 'sharp'] },
    // Local Whisper transcription of channel voice messages (whisper-service.ts).
    { outfile: 'bin/whisper.worker.js', external: ['@fugood/whisper.node'] },
    // JPEG frames for screen capture (screen-portal.ts, activityRecorderService.ts); falls back to a synchronous encode.
    { outfile: 'bin/jpegEncoder.worker.js', external: [] },
    // Presentation tools and previews (presentations/*Client.ts); no fallback.
    { outfile: 'bin/presentationCompiler.worker.js', external: [] },
    { outfile: 'bin/presentationRenderer.worker.js', external: ['@napi-rs/canvas'] },
    { outfile: 'bin/presentationMaterialExtractor.worker.js', external: ['@napi-rs/canvas'] },
];
