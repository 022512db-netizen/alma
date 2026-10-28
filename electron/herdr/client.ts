import net from 'net';
import os from 'os';
import path from 'path';

/**
 * herdr's JSON-lines socket API. The server answers one request per
 * connection, so every call dials afresh; an event subscription keeps its
 * connection open.
 */

export class HerdrRpcError extends Error {
    constructor(
        readonly code: string,
        message: string
    ) {
        super(message);
    }
}

/** The socket of a herdr session; `HERDR_SOCKET` wins for the default one. */
export function herdrSocketPath(session?: string): string {
    if (!session && process.env.HERDR_SOCKET) return process.env.HERDR_SOCKET;
    const base = path.join(os.homedir(), '.config', 'herdr');
    if (!session || session === 'default') return path.join(base, 'herdr.sock');
    return path.join(base, 'sessions', session, 'herdr.sock');
}

/** Topology events: each one means the snapshot is worth reading again. */
export const TOPOLOGY_EVENTS = [
    'workspace.created',
    'workspace.updated',
    'workspace.metadata_updated',
    'workspace.renamed',
    'workspace.moved',
    'workspace.reordered',
    'workspace.closed',
    'workspace.focused',
    'worktree.created',
    'worktree.opened',
    'worktree.removed',
    'tab.created',
    'tab.closed',
    'tab.focused',
    'tab.renamed',
    'tab.moved',
    'pane.created',
    'pane.closed',
    'pane.updated',
    'pane.focused',
    'pane.moved',
    'pane.exited',
    'pane.agent_detected',
    'layout.updated',
];

const MAX_LINE = 64 * 1024 * 1024;

export class HerdrClient {
    private seq = 0;

    constructor(readonly socket: string) {}

    private nextId(): string {
        return `alma:${++this.seq}`;
    }

    /** One request, one answer. `timeoutMs` bounds the whole exchange. */
    call(method: string, params: unknown = {}, timeoutMs = 10_000): Promise<unknown> {
        return new Promise((resolve, reject) => {
            const conn = net.createConnection(this.socket);
            let buf = '';
            let settled = false;
            const finish = (err: Error | null, value?: unknown) => {
                if (settled) return;
                settled = true;
                clearTimeout(timer);
                conn.destroy();
                if (err) reject(err);
                else resolve(value);
            };
            const timer = setTimeout(() => finish(new HerdrRpcError('timeout', `${method} timed out`)), timeoutMs);
            conn.setEncoding('utf8');
            conn.on('connect', () => conn.write(JSON.stringify({ id: this.nextId(), method, params: params ?? {} }) + '\n'));
            conn.on('data', chunk => {
                buf += chunk;
                if (buf.length > MAX_LINE) return finish(new HerdrRpcError('too_large', 'herdr answer too large'));
                const nl = buf.indexOf('\n');
                if (nl < 0) return;
                try {
                    const resp = JSON.parse(buf.slice(0, nl));
                    if (resp.error) finish(new HerdrRpcError(resp.error.code ?? 'error', resp.error.message ?? 'herdr error'));
                    else finish(null, resp.result);
                } catch (e) {
                    finish(e as Error);
                }
            });
            conn.on('error', err => finish(new HerdrRpcError('herdr_unavailable', err.message)));
            conn.on('close', () => finish(new HerdrRpcError('herdr_unavailable', 'herdr closed the connection')));
        });
    }

    async snapshot(): Promise<Record<string, unknown>> {
        const res = (await this.call('session.snapshot', {}, 5_000)) as { snapshot?: Record<string, unknown> } | null;
        if (!res?.snapshot) throw new HerdrRpcError('empty_snapshot', 'herdr returned no snapshot');
        return res.snapshot;
    }

    /**
     * Calls `onEvent` for every topology event until the returned function is
     * called or the connection drops (`onClose`).
     */
    subscribe(onEvent: (event: string) => void, onClose: (err: Error) => void): () => void {
        const conn = net.createConnection(this.socket);
        let buf = '';
        let first = true;
        let closed = false;
        const close = (err: Error) => {
            if (closed) return;
            closed = true;
            conn.destroy();
            onClose(err);
        };
        conn.setEncoding('utf8');
        conn.on('connect', () => {
            const subscriptions = TOPOLOGY_EVENTS.map(type => ({ type }));
            conn.write(JSON.stringify({ id: this.nextId(), method: 'events.subscribe', params: { subscriptions } }) + '\n');
        });
        conn.on('data', chunk => {
            buf += chunk;
            let nl: number;
            while ((nl = buf.indexOf('\n')) >= 0) {
                const line = buf.slice(0, nl);
                buf = buf.slice(nl + 1);
                try {
                    const msg = JSON.parse(line);
                    if (first) {
                        first = false;
                        if (msg.error) return close(new HerdrRpcError(msg.error.code ?? 'error', msg.error.message ?? 'subscribe failed'));
                        continue;
                    }
                    if (typeof msg.event === 'string') onEvent(msg.event);
                } catch {
                    /* a malformed line is skipped */
                }
            }
            if (buf.length > MAX_LINE) close(new Error('event line too large'));
        });
        conn.on('error', err => close(err));
        conn.on('close', () => close(new Error('herdr closed the event stream')));
        return () => {
            closed = true;
            conn.destroy();
        };
    }
}
