export type PendingSocket = Pick<WebSocket, 'onopen' | 'onmessage' | 'onclose' | 'onerror' | 'close'>;
export type PendingEvent<Request, Resolution> = { type: 'show'; request: Request } | { type: 'resolved'; decision: Resolution };

/** Preload-equivalent for a sandboxed window. No office-machine IPC or auto-approval. */
export function createConnectedPendingBridge<Request extends { requestId: string }, Resolution extends { requestId: string }, Answer>(
    client: { getPending: () => Promise<Request[]>; respond: (requestId: string, answer: Answer) => Promise<{ ok: boolean }> },
    createSocket: () => PendingSocket,
    decodeEvent: (data: unknown) => PendingEvent<Request, Resolution> | null,
    reportError: (error: unknown) => void = error => console.error('[HandoffPending]', error)
) {
    const show = new Set<(request: Request) => void>();
    const resolved = new Set<(resolution: Resolution) => void>();
    const snapshots = new Set<(requests: Request[]) => void>();
    let pending = new Map<string, Request>();
    let socket: PendingSocket | undefined;
    let reconnectTimer: ReturnType<typeof setTimeout> | undefined;
    let closed = false;
    let inFlight: Promise<Request[]> | undefined;
    let syncEpoch = 0;
    let changesDuringSync = new Map<string, Request | null>();
    const snapshot = () => Array.from(pending.values());
    const notifySnapshot = () => {
        for (const listener of snapshots) listener(snapshot());
    };
    const sync = (): Promise<Request[]> => {
        if (inFlight) return inFlight;
        const epoch = syncEpoch;
        const changes = new Map<string, Request | null>();
        changesDuringSync = changes;
        const operation = client
            .getPending()
            .then(requests => {
                if (closed || epoch !== syncEpoch) return snapshot();
                const next = new Map(requests.map(request => [request.requestId, request]));
                // A HTTP snapshot can arrive after a live decision/new request.
                // Replay those writes instead of resurrecting an already answered card.
                for (const [id, request] of changes) {
                    if (request) next.set(id, request);
                    else next.delete(id);
                }
                pending = next;
                notifySnapshot();
                return snapshot();
            })
            .finally(() => {
                if (inFlight === operation) {
                    inFlight = undefined;
                    changesDuringSync.clear();
                }
            });
        inFlight = operation;
        return operation;
    };
    const connect = () => {
        if (closed || socket) return;
        let current: PendingSocket;
        try {
            current = createSocket();
        } catch (error) {
            reportError(error);
            reconnectTimer = setTimeout(connect, 1000);
            return;
        }
        socket = current;
        current.onopen = () => {
            if (!closed && socket === current) void sync().catch(reportError);
        };
        current.onmessage = event => {
            if (closed || socket !== current || typeof event.data !== 'string') return;
            let data: PendingEvent<Request, Resolution> | null;
            try {
                data = decodeEvent(JSON.parse(event.data));
            } catch {
                return;
            }
            if (data?.type === 'show' && typeof data.request?.requestId === 'string') {
                pending.set(data.request.requestId, data.request);
                if (inFlight) changesDuringSync.set(data.request.requestId, data.request);
                for (const listener of show) listener(data.request);
            } else if (data?.type === 'resolved' && typeof data.decision?.requestId === 'string') {
                pending.delete(data.decision.requestId);
                if (inFlight) changesDuringSync.set(data.decision.requestId, null);
                for (const listener of resolved) listener(data.decision);
            }
        };
        current.onerror = reportError;
        current.onclose = () => {
            if (socket !== current) return;
            socket = undefined;
            syncEpoch++;
            inFlight = undefined;
            if (!closed) reconnectTimer = setTimeout(connect, 1000);
        };
    };
    const subscribe = <T>(listeners: Set<T>, listener: T) => {
        listeners.add(listener);
        connect();
        return () => {
            listeners.delete(listener);
        };
    };
    return {
        bridge: {
            onShow: (listener: (request: Request) => void) => subscribe(show, listener),
            onResolved: (listener: (resolution: Resolution) => void) => subscribe(resolved, listener),
            onPending: (listener: (requests: Request[]) => void) => subscribe(snapshots, listener),
            getPending: () => {
                connect();
                return sync();
            },
            respond: client.respond,
        },
        close: () => {
            closed = true;
            syncEpoch++;
            clearTimeout(reconnectTimer);
            socket?.close();
            socket = undefined;
            show.clear();
            resolved.clear();
            snapshots.clear();
        },
    };
}
