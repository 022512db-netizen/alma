type Part = { type?: string; text?: unknown; [key: string]: unknown };

function isToolPart(part: Part): boolean {
    return typeof part.type === 'string' && (part.type === 'dynamic-tool' || part.type.startsWith('tool-'));
}

function hasText(part: Part): boolean {
    return typeof part.text === 'string' && part.text.trim().length > 0;
}

/**
 * Show a finished turn's trailing reasoning as its answer when the turn has no
 * answer text of its own.
 *
 * Some models (Gemini through Antigravity-style gateways) sometimes write the
 * final answer as a thought part and end the turn without any text part. The
 * renderer folds reasoning together with tool calls, so the answer ended up
 * inside the "used N tools" fold and the turn looked like it had no output
 * (Discord #bug-report: SSNQ, Gemini via Magpie). When the last non-empty part
 * of a finished turn is reasoning and no answer text follows the last tool
 * call, that reasoning becomes a text part. A turn that does have answer text
 * is left alone. Call this only for finished turns: while streaming, trailing
 * reasoning is still thinking.
 *
 * A turn the user stopped mid-thinking also ends in reasoning with no text, but
 * that reasoning is unfinished thinking, not an answer. Promoting it dumped the
 * thoughts into the reply (Discord: ferock4669). The server marks such rows
 * `metadata.stopped`; pass it as `opts.stopped` and they are left alone.
 */
export function promoteTrailingReasoningToAnswer<T>(parts: T[], opts?: { stopped?: boolean }): T[] {
    if (opts?.stopped) return parts;
    let last = -1;
    for (let i = parts.length - 1; i >= 0; i--) {
        const p = parts[i] as Part;
        if (!p || typeof p !== 'object' || p.type === 'step-start') continue;
        if (p.type === 'text' && !hasText(p)) continue;
        last = i;
        break;
    }
    if (last < 0) return parts;
    const trailing = parts[last] as Part;
    if (trailing.type !== 'reasoning' || !hasText(trailing)) return parts;
    for (let i = last - 1; i >= 0; i--) {
        const p = parts[i] as Part;
        if (!p || typeof p !== 'object') continue;
        if (isToolPart(p)) break;
        if (p.type === 'text' && hasText(p)) return parts;
    }
    const next = parts.slice();
    next[last] = { type: 'text', text: (trailing.text as string).trim() } as T;
    return next;
}
