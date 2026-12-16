/**
 * In-app browser host bridge for the native desktop app (desktop-native).
 *
 * In Electron, `alma iab` (/api/iab/*) drives the artifact sidebar's
 * <webview> through IabManager (CDP on the guest WebContents). The native
 * app runs this server headless as a sidecar and draws its own web views,
 * so there is no WebContents to drive: instead the app dials
 * `/ws/iab-host`, registers as the host, and the /api/iab/* routes are
 * forwarded to it whenever Electron has no in-app browser bound.
 *
 * Wire (JSON text frames):
 *   server -> host : {type:'welcome', version, engine}
 *                      engine: IabManager's in-page Playwright-facade
 *                      script, so locator/click/type/read-dom keep one
 *                      implementation.
 *                    {type:'request', id, op, body}
 *                      op: the route after /api/iab/ (navigate, click, …).
 *   host -> server : {type:'hello', targets?}
 *                    {type:'targets', targets:[{workspaceId, url, title, env}]}
 *                    {type:'response', id, status, body}
 *
 * The newest host wins (one native app per server). A request with no
 * answer in REQUEST_TIMEOUT_MS fails with 504.
 */
import { WebSocket } from 'ws';

export const IAB_NATIVE_HOST_WS_PATH = '/ws/iab-host';
const REQUEST_TIMEOUT_MS = 60_000;

/** The routes the host answers. Everything else (envs, profiles, history, clipboard, fetch, pip/frame) stays on the server. */
const HOST_OPS = new Set([
    'status',
    'info',
    'navigate',
    'reload',
    'rebuild',
    'back',
    'forward',
    'screenshot',
    'click',
    'type',
    'eval',
    'scroll',
    'read-dom',
    'read',
    'viewport',
    'locator',
    'cdp',
    'upload',
    'download',
    'download-media',
    'dialog',
    'export',
    'export-gsuite',
    'cua',
    'get-visible-dom',
    'dom-click',
    'dom-type',
    'pip/show',
    'pip/hide',
    'pip/toggle',
    'pip/status',
]);

export interface IabNativeTarget {
    workspaceId: string;
    url: string;
    title?: string;
    env?: string;
}

interface Pending {
    resolve: (r: { status: number; body: unknown }) => void;
    timer: ReturnType<typeof setTimeout>;
}

class IabNativeHost {
    private ws: WebSocket | null = null;
    private seq = 0;
    private pending = new Map<string, Pending>();
    private targets: IabNativeTarget[] = [];
    private engine = '';
    private idPrefix = 'r';

    /** Set once by server.ts so this module needs no import of IabManager. */
    setEngine(source: string): void {
        this.engine = source;
    }

    isConnected(): boolean {
        return !!this.ws && this.ws.readyState === WebSocket.OPEN;
    }

    handles(op: string): boolean {
        return HOST_OPS.has(op);
    }

    listTargets(): IabNativeTarget[] {
        return this.isConnected() ? this.targets : [];
    }

    /**
     * `bridged`: the socket is the Go server's bridge for the host it holds
     * (go-bridge(iab-host) B66). Go has sent the welcome and replaces old
     * hosts itself; it relays the host's targets and the answers to what
     * this side asks, so the agent's browser tool and the herdr computer
     * ops work behind it too. Ids differ from Go's own (`r<n>`).
     */
    attach(ws: WebSocket, opts: { bridged?: boolean } = {}): void {
        const prev = this.ws;
        this.ws = ws;
        this.targets = [];
        this.idPrefix = opts.bridged ? 'n' : 'r';
        if (prev && prev !== ws && !opts.bridged) {
            try {
                prev.close(4000, 'replaced by a newer host');
            } catch {
                /* already closing */
            }
        }
        ws.on('message', data => {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any -- wire JSON from the native host
            let msg: any;
            try {
                msg = JSON.parse(data.toString());
            } catch {
                return;
            }
            if (!msg || typeof msg !== 'object') return;
            if ((msg.type === 'hello' || msg.type === 'targets') && Array.isArray(msg.targets)) {
                this.targets = msg.targets.filter((t: { workspaceId?: unknown } | null) => t && typeof t.workspaceId === 'string');
            } else if (msg.type === 'response' && typeof msg.id === 'string') {
                const p = this.pending.get(msg.id);
                if (!p) return;
                this.pending.delete(msg.id);
                clearTimeout(p.timer);
                const status = Number.isInteger(msg.status) && msg.status >= 100 && msg.status < 600 ? msg.status : 200;
                p.resolve({ status, body: msg.body ?? {} });
            }
        });
        ws.on('close', () => {
            if (this.ws !== ws) return;
            this.ws = null;
            this.targets = [];
            for (const [id, p] of this.pending) {
                clearTimeout(p.timer);
                p.resolve({ status: 503, body: { error: 'The in-app browser host disconnected.' } });
                this.pending.delete(id);
            }
        });
        if (opts.bridged) return;
        try {
            ws.send(JSON.stringify({ type: 'welcome', version: 1, engine: this.engine }));
        } catch {
            /* closing */
        }
    }

    /** Forward one /api/iab/<op> call to the host. */
    request(op: string, body: unknown): Promise<{ status: number; body: unknown }> {
        const ws = this.ws;
        if (!ws || ws.readyState !== WebSocket.OPEN) {
            return Promise.resolve({ status: 503, body: { error: 'No in-app browser host is connected.' } });
        }
        const id = `${this.idPrefix}${++this.seq}`;
        return new Promise(resolve => {
            const timer = setTimeout(() => {
                this.pending.delete(id);
                resolve({ status: 504, body: { error: `In-app browser host did not answer ${op} in time.` } });
            }, REQUEST_TIMEOUT_MS);
            this.pending.set(id, { resolve, timer });
            try {
                ws.send(JSON.stringify({ type: 'request', id, op, body: body ?? {} }));
            } catch (e) {
                clearTimeout(timer);
                this.pending.delete(id);
                resolve({ status: 503, body: { error: e instanceof Error ? e.message : String(e) } });
            }
        });
    }
}

export const iabNativeHost = new IabNativeHost();
