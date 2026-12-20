/**
 * The Context Window a user sets on a Claude Code model is handed to the
 * agent as CLAUDE_CODE_AUTO_COMPACT_WINDOW (acp-context-window.ts). Claude
 * Code reads that variable only from 2.1.304 on, and Alma runs the
 * adapter's bundled 2.1.197 unless the user's own `claude` is newer
 * (acp-claude-executable.ts). That bundled build ignores the variable and
 * compacts at the model's full window: with 200K set, a thread held
 * 305,922 tokens and never compacted (Discord: xiaoyumuxi).
 *
 * So Alma holds the line too. When the agent's context (its last
 * `usage_update.used`) has reached the set window, the next prompt is
 * preceded by `/compact`, which every Claude Code build understands. A
 * build that honours the variable compacts before this point, so the two
 * do not compact twice.
 */

/** Share of the set window at which Alma compacts before the next prompt. */
export const ACP_COMPACT_AT = 0.9;

const IMPLAUSIBLE_WINDOW = 100_000_000;

/**
 * `used` of a `usage_update`, 0 included: the agent reports 0 right after
 * compacting when it cannot measure what is left.
 */
export function acpUsedOf(update: unknown): number | undefined {
    const u = update as { sessionUpdate?: unknown; used?: unknown } | null | undefined;
    if (!u || typeof u !== 'object' || u.sessionUpdate !== 'usage_update') return undefined;
    return typeof u.used === 'number' && Number.isFinite(u.used) && u.used >= 0 ? Math.floor(u.used) : undefined;
}

/** CLAUDE_CODE_AUTO_COMPACT_WINDOW in the agent's env, with k/M suffixes as Claude Code takes them. */
export function acpCompactWindowOf(env: object | undefined | null): number | undefined {
    const raw = (env as { CLAUDE_CODE_AUTO_COMPACT_WINDOW?: unknown } | undefined | null)?.CLAUDE_CODE_AUTO_COMPACT_WINDOW;
    if (typeof raw !== 'string') return undefined;
    const m = /^(\d+(?:\.\d+)?)\s*([kKmM]?)$/.exec(raw.trim().replace(/_/g, ''));
    if (!m) return undefined;
    const n = Number(m[1]) * (m[2] === 'k' || m[2] === 'K' ? 1_000 : m[2] === 'm' || m[2] === 'M' ? 1_000_000 : 1);
    return Number.isFinite(n) && n >= 1000 && n <= IMPLAUSIBLE_WINDOW ? Math.floor(n) : undefined;
}

/** Whether a prompt should be preceded by /compact. */
export function acpCompactDue(used: number | undefined, window: number | undefined): boolean {
    return typeof used === 'number' && typeof window === 'number' && window > 0 && used >= window * ACP_COMPACT_AT;
}

/** The prompt that compacts a Claude Code session. */
export function acpCompactPrompt(sessionId: string): { sessionId: string; prompt: Array<{ type: 'text'; text: string }> } {
    return { sessionId, prompt: [{ type: 'text', text: '/compact' }] };
}
