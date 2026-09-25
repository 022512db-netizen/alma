/**
 * Runtime repair: give electron-updater's HTTP requests a working idle timeout.
 *
 * builder-util-runtime's HttpExecutor.addTimeOutHandler arms its 60s timeout
 * on the request's `socket` event. That is a Node http.ClientRequest event;
 * Electron's net.ClientRequest (what ElectronHttpExecutor uses) never emits
 * it — verified against Electron 38. So every updater request (blockmaps,
 * differential range requests, full download) has NO timeout at all: one
 * range request whose connection goes silent after the headers hangs the
 * download forever. The dialog then freezes on its last progress event —
 * "861.9 KB / 32.9 MB · 2.9 MB/s · ETA 11s" that never moves — and because
 * electron-updater keeps handing back the same pending downloadPromise,
 * cancelling and retrying cannot recover it either. Only a restart could.
 *
 * `session.closeAllConnections()` does not break such a request (verified),
 * so the timeout has to live at the request level. This replaces
 * addTimeOutHandler with an inactivity timer: re-armed on the response and on
 * every data chunk, and firing only after `timeout` ms with nothing received.
 * On fire it aborts the request and rejects through the same callback the
 * upstream handler used, so electron-updater's own error paths (differential →
 * full fallback, then our resumable rescue) take over.
 */

import { createRequire } from 'node:module';

// The main bundle is ESM; a bare `require` is undefined there.
const require = createRequire(import.meta.url);

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Listener = (...args: any[]) => void;

export interface IdleTimeoutRequest {
    on(event: string, listener: Listener): unknown;
    abort(): void;
}

export interface IdleTimeoutLogger {
    info: (message: string) => void;
    warn: (message: string) => void;
}

/**
 * Arm an inactivity timeout on one request. Exported for tests; production
 * code reaches it through the patched ElectronHttpExecutor prototype.
 */
export function armIdleTimeout(request: IdleTimeoutRequest, callback: (error: Error) => void, timeoutMs: number): void {
    let timer: ReturnType<typeof setTimeout> | null = null;
    let settled = false;
    const settle = () => {
        settled = true;
        if (timer) clearTimeout(timer);
        timer = null;
    };
    const arm = () => {
        if (settled) return;
        if (timer) clearTimeout(timer);
        timer = setTimeout(() => {
            if (settled) return;
            settle();
            try {
                request.abort();
            } catch {
                // Already torn down; the rejection below is what unblocks the download.
            }
            callback(new Error(`Request timed out: no data received for ${Math.round(timeoutMs / 1000)}s`));
        }, timeoutMs);
    };

    arm();
    request.on('redirect', arm);
    request.on('response', (response: { on(event: string, listener: Listener): unknown }) => {
        arm();
        response.on('data', arm);
        response.on('end', settle);
        response.on('error', settle);
        response.on('aborted', settle);
    });
    request.on('error', settle);
    request.on('abort', settle);
}

export function applyUpdaterIdleTimeoutPatch(logger: IdleTimeoutLogger): void {
    try {
        const mod = require('electron-updater/out/electronHttpExecutor');
        const proto = mod?.ElectronHttpExecutor?.prototype;
        if (!proto) {
            logger.warn('[IdleTimeoutPatch] ElectronHttpExecutor not found — leaving electron-updater as-is');
            return;
        }
        if (proto.__almaIdleTimeoutPatched) return;
        proto.addTimeOutHandler = function patchedAddTimeOutHandler(request: IdleTimeoutRequest, callback: (error: Error) => void, timeout?: number) {
            armIdleTimeout(request, callback, timeout && timeout > 0 ? timeout : 60_000);
        };
        proto.__almaIdleTimeoutPatched = true;
        logger.info('[IdleTimeoutPatch] electron-updater requests now time out after 60s without data');
    } catch (error) {
        logger.warn(`[IdleTimeoutPatch] could not patch electron-updater: ${error instanceof Error ? error.message : String(error)}`);
    }
}
