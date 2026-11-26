/**
 * Fetches of a thread snapshot, keyed by thread id, that a later caller may
 * join instead of starting its own download.
 *
 * Entering a thread with no cache starts SWR's fetch and ChatLayout's entry
 * refresh in the same commit — two full downloads of what can be a
 * multi-megabyte thread. A caller that passes `notBefore` (its entry fence)
 * joins a fetch in flight that was requested at or after that stamp: the
 * result proves exactly what the caller's own fetch would, and its stamp still
 * passes the fence. Without `notBefore`, or when the fetch in flight predates
 * it, the caller fetches anew.
 */
export function createJoinableThreadFetch<T>(nextStamp: () => number, fetchOnce: (id: string, requestedAt: number) => Promise<T>) {
    const inFlight = new Map<string, { requestedAt: number; promise: Promise<T> }>();
    return (id: string, notBefore?: number): Promise<T> => {
        const current = inFlight.get(id);
        if (current && notBefore !== undefined && current.requestedAt >= notBefore) return current.promise;
        const requestedAt = nextStamp();
        const promise = fetchOnce(id, requestedAt);
        const entry = { requestedAt, promise };
        inFlight.set(id, entry);
        const settle = () => {
            if (inFlight.get(id) === entry) inFlight.delete(id);
        };
        promise.then(settle, settle);
        return promise;
    };
}
