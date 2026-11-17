// A window onto a thread's active path, so a very long conversation (10k+
// messages) opens with its latest page instead of shipping every message —
// tens of MB through the relay to a phone — before anything shows.
//
//   GET /api/threads/:id?tail=N            the last N path messages
//   GET /api/threads/:id?before=<id>&limit=N  the N path messages before <id>
//
// The response carries `messagesOffset` (the path index of its first message)
// and `messagesTotal` (the full path length), so a client knows what is
// earlier. Without either parameter the endpoint is unchanged: every message.

export const THREAD_WINDOW_MAX = 2000;

export interface ThreadWindowRequest {
    tail?: number;
    before?: string;
    limit?: number;
}

export interface ThreadWindow {
    ids: string[];
    offset: number;
    total: number;
}

const clamp = (n: number) => Math.max(1, Math.min(THREAD_WINDOW_MAX, Math.floor(n)));

/** The request a query string asks for, or undefined for the whole path. */
export function parseThreadWindow(query: Record<string, unknown>): ThreadWindowRequest | undefined {
    const num = (v: unknown) => {
        const n = Number(Array.isArray(v) ? v[0] : v);
        return Number.isFinite(n) && n > 0 ? clamp(n) : undefined;
    };
    const before = typeof query.before === 'string' && query.before ? query.before : undefined;
    if (before) return { before, limit: num(query.limit) ?? 200 };
    const tail = num(query.tail);
    return tail ? { tail } : undefined;
}

/**
 * The slice of `path` a request asks for. `before` an id not on the path
 * returns null: the client's anchor is gone (a retry or edit replaced it), so
 * it should reload the tail rather than guess.
 */
export function windowActivePath(path: string[], req: ThreadWindowRequest): ThreadWindow | null {
    const total = path.length;
    if (req.before !== undefined) {
        const end = path.indexOf(req.before);
        if (end < 0) return null;
        const start = Math.max(0, end - clamp(req.limit ?? 200));
        return { ids: path.slice(start, end), offset: start, total };
    }
    const start = Math.max(0, total - clamp(req.tail ?? total));
    return { ids: path.slice(start), offset: start, total };
}
