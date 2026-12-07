/**
 * What a relay `herr` tells the phone about a failed local request.
 *
 * Node's fetch (undici) reports a body that broke mid-stream as a bare
 * "terminated", and a refused connection as "fetch failed": the useful part
 * (ECONNRESET, "other side closed", a socket timeout) sits in `error.cause`.
 * Sent as `error.message` alone, the phone and the relay log see only
 * "terminated" and nobody can tell what ended the stream (alma-relay#31).
 */
export function relayErrorMessage(error: unknown): string {
    const parts: string[] = [];
    let current: unknown = error;
    for (let depth = 0; current != null && depth < 4; depth++) {
        if (current instanceof Error) {
            const code = (current as { code?: unknown }).code;
            const text = current.message || current.name;
            const part = typeof code === 'string' && !text.includes(code) ? `${text} (${code})` : text;
            if (part && !parts.includes(part)) parts.push(part);
            current = (current as { cause?: unknown }).cause;
        } else {
            const text = String(current);
            if (text && !parts.includes(text)) parts.push(text);
            break;
        }
    }
    return (parts.join(': ') || 'Upstream error').slice(0, 300);
}
