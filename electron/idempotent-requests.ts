/**
 * A keyed request runs once. A phone that sends a prompt and loses its
 * tunnel before the answer comes back cannot tell whether the computer got
 * it; it sends the same request again on the next link with the same
 * X-Alma-Idempotency-Key, and the retry is answered with the first run's
 * response instead of running it twice (an agent given the same prompt
 * twice does the work twice). A retry that arrives while the first run is
 * still going waits for it.
 *
 * Mirrored by server-go/internal/idempotent (the Go server in front answers
 * keyed requests itself; this covers Node serving alone).
 */
import type { NextFunction, Request, Response } from 'express';

export const IDEMPOTENCY_HEADER = 'x-alma-idempotency-key';
export const IDEMPOTENT_REPLAY_HEADER = 'x-alma-idempotent-replay';

const MAX_KEY_LENGTH = 200;
/** Larger answers are passed through, not kept: a retry of one runs again. */
const MAX_BODY_BYTES = 1 << 20;

interface Entry {
    done: Promise<void>;
    finish: () => void;
    status: number;
    headers: Record<string, number | string | string[]>;
    /** null: too big to keep, or never finished. */
    body: Buffer | null;
    /** When the first run finished; 0 while it runs. */
    at: number;
}

export interface IdempotencyOptions {
    ttlMs?: number;
    max?: number;
    /** How long a retry waits for a first run that never ends. */
    waitMs?: number;
    now?: () => number;
}

export function idempotencyKeyOf(req: Request): string | null {
    if (req.method === 'GET' || req.method === 'HEAD' || req.method === 'OPTIONS') return null;
    const key = req.headers[IDEMPOTENCY_HEADER];
    if (typeof key !== 'string' || !key || key.length > MAX_KEY_LENGTH) return null;
    return key;
}

export function createIdempotencyMiddleware(options: IdempotencyOptions = {}) {
    const ttl = options.ttlMs ?? 10 * 60_000;
    const max = options.max ?? 512;
    const waitMs = options.waitMs ?? 120_000;
    const now = options.now ?? Date.now;
    const entries = new Map<string, Entry>();

    const sweep = () => {
        const t = now();
        for (const [k, e] of entries) if (e.at && t - e.at > ttl) entries.delete(k);
        if (entries.size <= max) return;
        const finished = [...entries].filter(([, e]) => e.at).sort((a, b) => a[1].at - b[1].at);
        for (const [k] of finished) {
            if (entries.size <= max) break;
            entries.delete(k);
        }
    };

    const middleware = (req: Request, res: Response, next: NextFunction) => {
        const key = idempotencyKeyOf(req);
        if (!key || req.path.startsWith('/__alma_go')) return next();
        sweep();
        const k = `${req.method} ${req.path} ${key}`;
        const existing = entries.get(k);
        if (existing) {
            let timer: ReturnType<typeof setTimeout> | undefined;
            const timedOut = new Promise<'timeout'>(resolve => {
                timer = setTimeout(() => resolve('timeout'), waitMs);
            });
            void Promise.race([existing.done.then(() => 'done' as const), timedOut]).then(outcome => {
                clearTimeout(timer);
                if (res.headersSent || res.writableEnded || res.destroyed) return;
                if (outcome === 'timeout') {
                    res.status(504).json({ error: 'The first try of this request is still running' });
                    return;
                }
                if (!existing.body) return next();
                for (const [h, v] of Object.entries(existing.headers)) res.setHeader(h, v);
                res.setHeader(IDEMPOTENT_REPLAY_HEADER, '1');
                res.status(existing.status).end(existing.body);
            });
            return;
        }

        let finish!: () => void;
        const done = new Promise<void>(resolve => (finish = resolve));
        const entry: Entry = { done, finish, status: 0, headers: {}, body: null, at: 0 };
        entries.set(k, entry);

        // Capture what the handler writes. Its caller (the phone's tunnel)
        // may be gone by the time it answers; the answer is kept anyway, for
        // the retry that is coming.
        const chunks: Buffer[] = [];
        let size = 0;
        let overflow = false;
        const take = (chunk: unknown, encoding?: unknown) => {
            if (chunk == null || typeof chunk === 'function') return;
            const buf = Buffer.isBuffer(chunk)
                ? chunk
                : typeof chunk === 'string'
                  ? Buffer.from(chunk, typeof encoding === 'string' ? (encoding as BufferEncoding) : 'utf8')
                  : chunk instanceof Uint8Array
                    ? Buffer.from(chunk)
                    : null;
            if (!buf) return;
            size += buf.length;
            if (size > MAX_BODY_BYTES) overflow = true;
            else chunks.push(buf);
        };
        const settle = () => {
            if (entry.at) return;
            entry.status = res.statusCode;
            entry.headers = { ...res.getHeaders() } as Entry['headers'];
            entry.body = overflow ? null : Buffer.concat(chunks);
            entry.at = now() || 1;
            entry.finish();
        };
        const write = res.write.bind(res) as (...args: unknown[]) => boolean;
        const end = res.end.bind(res) as (...args: unknown[]) => Response;
        (res as unknown as { write: (...args: unknown[]) => boolean }).write = (...args: unknown[]) => {
            take(args[0], args[1]);
            return write(...args);
        };
        (res as unknown as { end: (...args: unknown[]) => Response }).end = (...args: unknown[]) => {
            take(args[0], args[1]);
            const out = end(...args);
            settle();
            return out;
        };
        next();
    };
    return Object.assign(middleware, { size: () => entries.size });
}
