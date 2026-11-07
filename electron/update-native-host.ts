/**
 * Auto-update bridge for the native desktop app (desktop-native).
 *
 * In Electron, /api/update/* (`alma update`, the web UI) drive
 * electron-updater in this process. The native app runs this server
 * headless as a sidecar and updates itself (internal/nupdate), so it
 * registers a loopback endpoint here and the four routes are forwarded to
 * it while it answers:
 *
 *   POST /api/update/native-host {url, token}   (loopback callers only)
 *   GET  <url>/status    -> AppInfo
 *   POST <url>/check     -> ManualUpdateResult
 *   POST <url>/download  -> {success, error?}
 *   POST <url>/install   -> {status:'installing'}
 *
 * each with the header X-Alma-Update-Token: <token>. The bodies are
 * auto-updater.ts's, so callers cannot tell the two apart. When the host
 * is gone (the app quit, a stale registration) the routes fall back to
 * auto-updater.ts.
 */

export type UpdateNativeOp = 'status' | 'check' | 'download' | 'install';

interface UpdateNativeHost {
    url: string;
    token: string;
}

let host: UpdateNativeHost | null = null;

const TIMEOUT_MS: Record<UpdateNativeOp, number> = {
    status: 10_000,
    check: 90_000,
    download: 60 * 60_000, // origin's download answers when it is done
    install: 10_000,
};

/** Whether a request came from this machine. */
export function isLoopbackAddress(addr: string | undefined): boolean {
    if (!addr) return false;
    return addr === '127.0.0.1' || addr === '::1' || addr === '::ffff:127.0.0.1';
}

/** Registers the native app's endpoint; returns an error message or null. */
export function registerUpdateNativeHost(url: unknown, token: unknown): string | null {
    if (typeof url !== 'string' || typeof token !== 'string' || token.length < 16) {
        return 'url and token (16+ characters) are required';
    }
    let parsed: URL;
    try {
        parsed = new URL(url);
    } catch {
        return 'invalid url';
    }
    if (parsed.protocol !== 'http:' || !['127.0.0.1', '[::1]', 'localhost'].includes(parsed.hostname)) {
        return 'the update host must be an http loopback URL';
    }
    host = { url: url.replace(/\/+$/, ''), token };
    return null;
}

export function hasUpdateNativeHost(): boolean {
    return host !== null;
}

/**
 * Forwards op to the native app. Null when there is no host or it did not
 * answer (it is then dropped), so the caller falls back to Electron's
 * updater.
 */
export async function forwardToUpdateNativeHost(op: UpdateNativeOp): Promise<{ status: number; body: unknown } | null> {
    const h = host;
    if (!h) return null;
    try {
        const res = await fetch(`${h.url}/${op}`, {
            method: op === 'status' ? 'GET' : 'POST',
            headers: { 'X-Alma-Update-Token': h.token },
            signal: AbortSignal.timeout(TIMEOUT_MS[op]),
        });
        const body = await res.json();
        return { status: res.status, body };
    } catch (error) {
        const timedOut = (error as Error | undefined)?.name === 'TimeoutError';
        if (!timedOut && host === h) host = null;
        if (timedOut) {
            return {
                status: 504,
                body: op === 'download' ? { success: false, error: 'Update host timed out' } : { status: 'error', message: 'Update host timed out' },
            };
        }
        return null;
    }
}
