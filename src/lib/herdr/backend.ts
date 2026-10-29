// Where a herdr host's API lives, as the renderer reaches it. This computer's
// own herdr is behind the local server's /api/herdr routes; a remembered
// computer is behind the main process's tunnel, at
// /api/herdr-remote/<token>/<host>/… on the same local server (see
// electron/herdr-remote). Either way the paths after the base are the ones
// the iOS app uses, so everything above this file is the same for both.

/* eslint-disable @typescript-eslint/no-explicit-any */

export const LOCAL_HOST_ID = 'local';

export class HerdrHttpError extends Error {
    constructor(
        message: string,
        readonly status: number
    ) {
        super(message);
    }
}

export interface HerdrResponse {
    status: number;
    ok: boolean;
    json: any;
}

export class HerdrBackend {
    constructor(
        /** `local`, or the remembered host's id. */
        readonly hostId: string,
        /** http(s)://127.0.0.1:port, or that plus the remote prefix. */
        private readonly base: string
    ) {}

    url(path: string): string {
        return this.base + path;
    }

    wsUrl(path: string): string {
        return this.base.replace(/^http/, 'ws') + path;
    }

    async request(
        method: string,
        path: string,
        init: { json?: unknown; body?: BodyInit; headers?: Record<string, string>; signal?: AbortSignal } = {}
    ): Promise<HerdrResponse> {
        const headers: Record<string, string> = { ...init.headers };
        let body = init.body;
        if (init.json !== undefined) {
            headers['content-type'] = 'application/json';
            body = JSON.stringify(init.json);
        }
        const res = await fetch(this.url(path), { method, headers, body, signal: init.signal });
        const text = await res.text();
        let json: any = null;
        try {
            json = text ? JSON.parse(text) : null;
        } catch {
            // An older Alma answers unknown routes with its web app.
        }
        return { status: res.status, ok: res.ok, json };
    }

    get(path: string, signal?: AbortSignal) {
        return this.request('GET', path, { signal });
    }

    post(path: string, json: unknown) {
        return this.request('POST', path, { json });
    }

    put(path: string, json: unknown) {
        return this.request('PUT', path, { json });
    }

    socket(path: string): WebSocket {
        return new WebSocket(this.wsUrl(path));
    }
}

/** Resolves the local server's base URL once. */
let baseURL: Promise<string> | null = null;
export function localBaseURL(): Promise<string> {
    if (!baseURL) {
        baseURL = window.apiServer.getInfo().then(info => {
            if (!info.baseURL) throw new Error('API server not available');
            return info.baseURL;
        });
        baseURL.catch(() => (baseURL = null));
    }
    return baseURL;
}

export function backendFor(hostId: string, base: string, token: string): HerdrBackend {
    if (hostId === LOCAL_HOST_ID) return new HerdrBackend(hostId, base);
    return new HerdrBackend(hostId, `${base}/api/herdr-remote/${token}/${hostId}`);
}
