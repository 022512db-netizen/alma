type Part = { type?: string; text?: unknown; [key: string]: unknown };

function isToolPart(part: Part): boolean {
    return typeof part.type === 'string' && (part.type === 'dynamic-tool' || part.type.startsWith('tool-'));
}

function hasText(part: Part): boolean {
    return typeof part.text === 'string' && part.text.trim().length > 0;
}

/**
 * A Claude thinking block: reasoning that carries an Anthropic signature or a
 * redacted payload. Claude never answers in thinking — the text is a summary
 * of its private reasoning ("I'm checking…, I'm weighing…"), so it is never an
 * answer to promote.
 */
function isClaudeThinking(part: Part): boolean {
    for (const key of ['providerMetadata', 'providerOptions'] as const) {
        const anthropic = (part[key] as { anthropic?: { signature?: unknown; redactedData?: unknown } } | undefined)?.anthropic;
        if (anthropic && (anthropic.signature || anthropic.redactedData)) return true;
    }
    return false;
}

/**
 * Turn ends after which trailing reasoning is cut-off thinking, never an
 * answer: a refusal or content filter (a provider that blocked the request
 * mid-stream), an error, or an abort.
 */
const NON_ANSWER_TURN_ENDS = new Set(['refusal', 'content_filter', 'content-filter', 'error', 'abort', 'aborted', 'SAFETY', 'PROHIBITED_CONTENT']);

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
 *
 * Two more cases are never promoted (Discord: 琪露诺, Claude Opus 5.5 through an
 * Anthropic-format gateway that blocked the request as distillation): a turn
 * whose `metadata.turnEndReason` is a refusal, filter, error or abort, and a
 * Claude thinking block (signed or redacted) — its summarized thinking was
 * shown as the reply body.
 */
export function promoteTrailingReasoningToAnswer<T>(parts: T[], opts?: { stopped?: boolean; turnEndReason?: string }): T[] {
    if (opts?.stopped) return parts;
    if (opts?.turnEndReason && NON_ANSWER_TURN_ENDS.has(opts.turnEndReason)) return parts;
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
    if (trailing.type !== 'reasoning' || !hasText(trailing) || isClaudeThinking(trailing)) return parts;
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
