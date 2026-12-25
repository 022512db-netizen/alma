/** The shortest limit a command can be given. */
export const BASH_MIN_TIMEOUT_MS = 1_000;

export const BASH_MIN_TIMEOUT_MESSAGE =
    'Too small: timeout_ms is in milliseconds and at least 1000 (one second); 120 seconds is 120000';

/**
 * Bash's input with a `timeout` read as the `timeout_ms` it is now: models
 * still write that name, from habit or from an older chat. It says no unit,
 * so its size does: under 1000 is seconds (at most the ten minutes a command
 * may have), the rest is milliseconds. Whatever is no number stays as it is
 * and the schema refuses it. The same as Go's bashInput (bash_input.go).
 */
export function bashInput(input: unknown): unknown {
    if (!input || typeof input !== 'object' || Array.isArray(input) || !('timeout' in input)) return input;
    const { timeout, ...rest } = input as Record<string, unknown>;
    if ('timeout_ms' in rest || timeout === null || timeout === undefined) return rest;
    const n = typeof timeout === 'string' && /^\d+(\.\d+)?$/.test(timeout) ? Number(timeout) : timeout;
    return { ...rest, timeout_ms: typeof n === 'number' && n > 0 && n < 1_000 ? Math.min(Math.round(n * 1_000), 600_000) : n };
}
