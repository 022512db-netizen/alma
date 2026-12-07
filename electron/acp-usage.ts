/**
 * Token counts for an ACP turn (Discord: Xmegz — Claude Code showed 0 tokens
 * on the Usage page). @mcpc-tech/acp-ai-provider ends every turn with every
 * count undefined, although the agent's PromptResponse carries `usage`
 * (ACP Usage, unstable): claude-agent-acp fills it per turn. This maps that
 * usage to the language model's, for the finish part the provider left empty.
 * server-go/ai/acp/stream.go (promptUsage) is the Go twin.
 */

export interface AcpModelUsage {
    inputTokens: { total: number; noCache: number; cacheRead: number; cacheWrite: number };
    outputTokens: { total: number; text: number | undefined; reasoning: number | undefined };
}

function count(v: unknown): number | undefined {
    return typeof v === 'number' && Number.isFinite(v) && v >= 0 ? Math.floor(v) : undefined;
}

/** The model usage of a PromptResponse, or undefined when it reports none. */
export function acpPromptUsage(response: unknown): AcpModelUsage | undefined {
    const u = (response as { usage?: Record<string, unknown> | null } | null | undefined)?.usage;
    if (!u || typeof u !== 'object') return undefined;
    const input = count(u.inputTokens);
    const output = count(u.outputTokens);
    if (input === undefined && output === undefined) return undefined;
    const inTok = input ?? 0;
    const outTok = output ?? 0;
    const read = count(u.cachedReadTokens) ?? 0;
    const write = count(u.cachedWriteTokens) ?? 0;
    const total = count(u.totalTokens);
    // ACP leaves open whether inputTokens counts the cached tokens. A total
    // that covers input, output and both caches says it does not
    // (claude-agent-acp sums all four); otherwise they are inside it.
    const cacheOutside = read + write > 0 && total !== undefined && total >= inTok + outTok + read + write;
    const noCache = cacheOutside ? inTok : Math.max(0, inTok - read - write);
    const reasoning = count(u.thoughtTokens);
    return {
        inputTokens: { total: noCache + read + write, noCache, cacheRead: read, cacheWrite: write },
        outputTokens: {
            total: outTok,
            text: reasoning !== undefined ? Math.max(0, outTok - reasoning) : undefined,
            reasoning,
        },
    };
}

/**
 * `used` of an ACP `usage_update`: the tokens in the agent's context right
 * now. Undefined for any other update, or one without a count.
 */
export function acpContextUsed(update: unknown): number | undefined {
    const u = update as { sessionUpdate?: unknown; used?: unknown } | null | undefined;
    if (!u || typeof u !== 'object' || u.sessionUpdate !== 'usage_update') return undefined;
    const used = count(u.used);
    return used ? used : undefined;
}

/**
 * The turn's usage measured against the context the agent says it holds.
 *
 * A PromptResponse's usage covers the whole turn: agy (and Claude Code) add
 * up the input of every model request the turn made, so a turn of a dozen
 * tool calls reported 2,086,358 input tokens on a 1,048,576 window, and the
 * gauge read 199% and auto-compacted a conversation that fit (Discord:
 * tangcuyu). Alma's usage is the last request's, which is what the gauge,
 * the overflow check and auto-compaction measure; the agent's latest
 * `usage_update.used` is that. Where the sum is larger, the input counts are
 * scaled down to it, keeping the cache split; the output stays as reported.
 */
export function withContextUsed(usage: AcpModelUsage | undefined, used: number | undefined): AcpModelUsage | undefined {
    if (!used) return usage;
    if (!usage) {
        return {
            inputTokens: { total: used, noCache: used, cacheRead: 0, cacheWrite: 0 },
            outputTokens: { total: 0, text: undefined, reasoning: undefined },
        };
    }
    const input = usage.inputTokens;
    if (input.total <= used) return usage;
    const f = used / input.total;
    const cacheRead = Math.round(input.cacheRead * f);
    const cacheWrite = Math.round(input.cacheWrite * f);
    const noCache = Math.max(0, used - cacheRead - cacheWrite);
    return { ...usage, inputTokens: { total: noCache + cacheRead + cacheWrite, noCache, cacheRead, cacheWrite } };
}

/** True when a finish part's usage has no counts (what the provider sends). */
export function acpUsageIsEmpty(usage: unknown): boolean {
    const u = usage as { inputTokens?: { total?: unknown }; outputTokens?: { total?: unknown } } | null | undefined;
    return u?.inputTokens?.total == null && u?.outputTokens?.total == null;
}
