/**
 * JPEG encoder worker.
 *
 * Runs in a Node worker_thread so the JPEG encode (which is otherwise a
 * synchronous `nativeImage.toJPEG()` call blocking the Electron main process
 * for 20-60ms per frame) happens off the main thread. Used by the Activity
 * Recorder's desktopCapturer fallback path (Windows/Linux, or macOS when the
 * ScreenCaptureKit daemon is unavailable — on macOS the daemon already encodes
 * off-process, see activityRecorderService.captureViaNativeDaemon).
 *
 * jpeg-js is pure JavaScript, so this worker is fully self-contained once
 * bundled — no native modules to unpack from the asar.
 */
import { parentPort } from 'node:worker_threads';
import jpeg from 'jpeg-js';

interface EncodeRequest {
    id: number;
    /** Raw pixel buffer from Electron `nativeImage.toBitmap()` — BGRA order. */
    bitmap: ArrayBuffer;
    width: number;
    height: number;
    /** JPEG quality 1-100. */
    quality: number;
}

if (!parentPort) {
    throw new Error('jpegEncoder.worker must be run as a worker_thread');
}

parentPort.on('message', (req: EncodeRequest) => {
    try {
        const src = new Uint8Array(req.bitmap);
        // Electron's toBitmap() returns BGRA; jpeg-js expects RGBA. Swap R/B
        // in place (the buffer was transferred to us, so mutation is safe).
        for (let i = 0; i < src.length; i += 4) {
            const b = src[i];
            src[i] = src[i + 2];
            src[i + 2] = b;
        }
        const encoded = jpeg.encode({ data: Buffer.from(src.buffer), width: req.width, height: req.height }, req.quality);
        const out = encoded.data;
        // Transfer the encoded buffer back to avoid a copy.
        const ab = out.buffer.slice(out.byteOffset, out.byteOffset + out.byteLength) as ArrayBuffer;
        parentPort!.postMessage({ id: req.id, ok: true, jpeg: ab }, [ab]);
    } catch (err) {
        parentPort!.postMessage({ id: req.id, ok: false, error: err instanceof Error ? err.message : String(err) });
    }
});
