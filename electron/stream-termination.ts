// Deliberately no 'aborted': an AbortError while the controller is still
// registered is one of our own aborts (steering, compaction restart), not a
// transport failure.
const STREAM_TERMINATION_MESSAGES = ['terminated', 'other side closed', 'socket hang up', 'premature close'];
const STREAM_TERMINATION_CODES = new Set(['UND_ERR_SOCKET', 'ECONNRESET', 'EPIPE', 'ERR_STREAM_PREMATURE_CLOSE']);

/**
 * True when a fetch body died underneath us (undici "terminated" and the
 * socket errors it wraps as `cause`). Walks the cause chain so the bare
 * TypeError at the top does not hide the ECONNRESET three levels down.
 */
export function isStreamTerminationError(error: unknown, depth = 0): boolean {
    if (!(error instanceof Error) || depth > 4) return false;
    const lower = (error.message || '').toLowerCase().trim();
    if (STREAM_TERMINATION_MESSAGES.some(m => lower.includes(m))) return true;
    const code = (error as { code?: unknown }).code;
    if (typeof code === 'string' && STREAM_TERMINATION_CODES.has(code)) return true;
    return isStreamTerminationError((error as { cause?: unknown }).cause, depth + 1);
}
