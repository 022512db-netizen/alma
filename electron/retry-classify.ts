/**
 * Errors a turn must not retry: nothing about them changes in the seconds a
 * backoff waits. Discord (Sloan): a refused connection, a 401 and a spent
 * usage limit ("try again before 18:00 UTC+8") were each retried the full
 * budget, the user watching a spinner for minutes before the error that was
 * already certain on the first attempt.
 *
 * - The endpoint is not there: ECONNREFUSED, ENOTFOUND (a dead local proxy,
 *   a mistyped base URL).
 * - The provider refused the caller, not the load: 4xx other than 408 / 409
 *   / 429.
 * - A usage limit or a quota is spent: it lifts in hours, or when the user
 *   pays — a 429 that says so is not a rate limit.
 */

type Rec = Record<string, unknown>;

function rec(v: unknown): Rec | undefined {
    return v !== null && typeof v === 'object' ? (v as Rec) : undefined;
}

/** The error and everything it wraps (lastError, cause, errors[]), once each. */
function chain(error: unknown): Rec[] {
    const out: Rec[] = [];
    const seen = new Set<unknown>();
    const queue: unknown[] = [error];
    while (queue.length && out.length < 16) {
        const r = rec(queue.shift());
        if (!r || seen.has(r)) continue;
        seen.add(r);
        out.push(r);
        queue.push(r.lastError, r.cause, r.originalError);
        if (Array.isArray(r.errors)) queue.push(...r.errors);
    }
    return out;
}

const UNREACHABLE = new Set(['ECONNREFUSED', 'ENOTFOUND']);
const USAGE_LIMIT =
    /usage limit|usage_limit|insufficient_quota|exceeded your current quota|quota (?:has been )?exceeded|out of credits|credit balance is too low|insufficient (?:balance|credits?)|billing hard limit|余额不足|额度已用完|用量已达上限/i;

export type FatalReason = 'unreachable' | 'client' | 'usage-limit';

/** Why retrying this error cannot help, or null when it might. */
export function fatalProviderError(error: unknown): FatalReason | null {
    const links = chain(error);
    let text = '';
    for (const r of links) {
        if (typeof r.code === 'string' && UNREACHABLE.has(r.code)) return 'unreachable';
        const errno = rec(r.cause)?.code;
        if (typeof errno === 'string' && UNREACHABLE.has(errno)) return 'unreachable';
        if (typeof r.message === 'string') text += r.message + '\n';
        if (typeof r.responseBody === 'string') text += r.responseBody + '\n';
    }
    // Go's wording too (Go-run turns): "dial tcp 127.0.0.1:7777: connect: connection refused".
    if (/\bECONNREFUSED\b|\bENOTFOUND\b|connect: connection refused|: no such host\b/i.test(text)) return 'unreachable';
    if (USAGE_LIMIT.test(text)) return 'usage-limit';
    // A provider fault mislabelled as a 400 (Fireworks' NaN): isRetryableError retries it.
    if (/floating point nan|not-a-number/i.test(text)) return null;
    for (const r of links) {
        const s = typeof r.statusCode === 'number' ? r.statusCode : typeof r.status === 'number' ? r.status : undefined;
        if (s !== undefined && s >= 400 && s < 500 && s !== 408 && s !== 409 && s !== 429) return 'client';
    }
    return null;
}

const MS_MIN = 60_000;

/**
 * When a usage limit written into the message lifts: "try again before 18:00
 * UTC+8", "resets at 3:00 PM (UTC-5)", "after 2026-11-22 18:00 UTC". Clock
 * times are the next such time after `now`. Undefined when none is written.
 */
export function usageLimitResetFromText(text: string, now = Date.now()): string | undefined {
    const iso = /(?:before|after|until|at|resets?(?: at)?)\s+(\d{4}-\d{2}-\d{2}[T ]\d{1,2}:\d{2}(?::\d{2})?)\s*(?:\(?\s*(?:UTC|GMT)\s*([+-]\d{1,2})?(?::?(\d{2}))?\s*\)?|Z)?/i.exec(text);
    if (iso) {
        const off = iso[2] ? Number(iso[2]) * 60 + Math.sign(Number(iso[2]) || 1) * Number(iso[3] ?? 0) : 0;
        const base = Date.parse(iso[1].replace(' ', 'T') + 'Z');
        if (Number.isFinite(base)) return new Date(base - off * MS_MIN).toISOString();
    }
    const clock = /(?:before|after|until|at|resets?(?: at)?)\s+(\d{1,2}):(\d{2})\s*(am|pm)?\s*\(?\s*(?:UTC|GMT)\s*([+-]\d{1,2})?(?::?(\d{2}))?/i.exec(text);
    if (!clock) return undefined;
    let h = Number(clock[1]);
    const m = Number(clock[2]);
    const ap = clock[3]?.toLowerCase();
    if (ap === 'pm' && h < 12) h += 12;
    if (ap === 'am' && h === 12) h = 0;
    if (h > 23 || m > 59) return undefined;
    const offH = clock[4] ? Number(clock[4]) : 0;
    const offMin = offH * 60 + Math.sign(offH || 1) * Number(clock[5] ?? 0);
    const d = new Date(now);
    let at = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate(), h, m) - offMin * MS_MIN;
    while (at <= now) at += 24 * 60 * MS_MIN;
    while (at - now > 24 * 60 * MS_MIN) at -= 24 * 60 * MS_MIN;
    return new Date(at).toISOString();
}
