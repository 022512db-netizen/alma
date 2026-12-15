/**
 * The turn-start auto-compaction decision of prepareTurnRequest: the
 * usage-anchored (or heuristic) estimate of the request against the
 * threshold, the wire/estimate ratio it measures, the anti-thrash state and
 * the churn guard. A pure function of the inputs: the caller applies the
 * wire ratio and thrash updates and prints the log lines in order.
 *
 * go-bridge(compactdecide): the Go server decides
 * (server-go/internal/turns/compact_decide.go); POST
 * /__alma_go/turn/compact-decide answers {"result": TurnCompactDecision} or
 * {"fallback": reason}, and on a fallback (or a failed request) the Node
 * decision below runs. A body with a lone surrogate stays here (Go's
 * decoding would replace it). ALMA_NODE_COMPACT_DECIDE=1 (on the Go server)
 * keeps it all here.
 */
import type { UIMessage } from 'ai';
import { compactionTargetTokenLimit, findWithinTurnPartSplit, getBudgetAwareKeepIndex, wireToEstimateRatio } from './context-compactor';
import { computeTotalContextTokens, estimateTotalContextTokens, shouldCompact } from './token-counter';

/** One active-path row, as much of it as the decision reads. */
export interface TurnCompactDecideRow {
    /** The row's database id. */
    id: string;
    /** message.id */
    uiId: string;
    /** message.role */
    role: string;
    metadata: {
        isCompacted?: unknown;
        isCompactionIndicator?: unknown;
        liveTurnMessageId?: unknown;
        usage?: unknown;
    };
}

export interface TurnCompactDecideInput {
    threadId: string;
    rows: TurnCompactDecideRow[];
    /** messagesWithMemory: what the request will carry. */
    messages: UIMessage[];
    systemPrompt: string;
    toolDefinitionTokens: number;
    fixedOverheadTokens: number;
    contextWindow: number;
    /** autoCompactSettings.threshold || 80 */
    threshold: number;
    /** autoCompactSettings.keepRecentMessages || 4 */
    configuredKeepRecentMessages: number;
    /** wireRatioFor(threadId) */
    wireRatio: number;
    /** compactionThrashState.get(threadId)?.phase */
    thrash: 'verify' | 'suspended' | null;
    /** True when switching between distinct tokenizer families (e.g. Gemini -> Claude). */
    crossModelFamily?: boolean;
    /**
     * Token delta from images excluded/restored via "Images in context" since
     * the last assistant message's stored usage was measured (negative when
     * images were removed). Omitted when 0.
     */
    excludedImageTokenDelta?: number;
}

/**
 * Coarse tokenizer family for a model string so cross-family switches
 * (e.g. Gemini -> Claude on CJK/logs) do not trust the previous family's
 * stored token count or wire/estimate ratio (Discord: iamguantik).
 */
export function modelTokenizerFamily(model: string | null | undefined): string {
    const raw = (model ?? '').trim();
    const idx = raw.lastIndexOf(':');
    const s = (idx >= 0 ? raw.slice(idx + 1) : raw).toLowerCase();
    if (!s) return '';
    if (s.includes('claude')) return 'claude';
    if (s.includes('gemini')) return 'gemini';
    if (s.includes('deepseek')) return 'deepseek';
    if (s.includes('qwen')) return 'qwen';
    if (s.includes('glm')) return 'glm';
    if (s.includes('gpt-') || s.includes('codex') || s.startsWith('o1') || s.startsWith('o3') || s.startsWith('o4')) return 'openai';
    return '';
}

export function isCrossModelFamily(prevModel: string | null | undefined, nextModel: string | null | undefined): boolean {
    const pf = modelTokenizerFamily(prevModel);
    const nf = modelTokenizerFamily(nextModel);
    return pf !== '' && nf !== '' && pf !== nf;
}

export interface TurnCompactDecision {
    shouldCompact: boolean;
    /** The ratio the compaction budget uses from here on. */
    wireRatio: number;
    /** rememberWireRatio(threadId, wireRatio) */
    rememberWireRatio: boolean;
    /** compactionThrashState: leave it, set it to suspended, or delete it. */
    thrash: 'keep' | 'suspended' | 'delete';
    logs: Array<{ level: 'log' | 'warn'; text: string }>;
}

export function decideTurnStartCompactionInNode(input: TurnCompactDecideInput): TurnCompactDecision {
    const { rows, messages: messagesWithMemory, systemPrompt, contextWindow, threshold, fixedOverheadTokens, toolDefinitionTokens } = input;
    const logs: TurnCompactDecision['logs'] = [];
    let thrashUpdate: TurnCompactDecision['thrash'] = 'keep';
    let rememberWireRatio = false;
    let shouldDoCompact = false;

    // Mirror the context gauge (GET /context-usage): the last bubble that
    // was generated on the CURRENT context is the wire truth. A compaction
    // indicator persisted at turn end sits after the bubble it compacted,
    // yet that bubble's last step already ran on the compacted context
    // (liveTurnMessageId); a pre-request or manual compaction makes every
    // earlier usage stale.
    let lastCompactionIndex = -1;
    for (let i = rows.length - 1; i >= 0; i--) {
        if (rows[i].metadata?.isCompactionIndicator) {
            lastCompactionIndex = i;
            break;
        }
    }
    const liveTurnMessageId = lastCompactionIndex >= 0 ? rows[lastCompactionIndex].metadata?.liveTurnMessageId : undefined;
    let lastAssistantUsage: { inputTokens: number; outputTokens: number; cacheReadTokens: number } | undefined;
    let lastAssistantUsageMessageId: string | undefined;
    let lastAssistantIsSummary = false;
    for (let i = rows.length - 1; i >= 0; i--) {
        const msg = rows[i];
        if (msg.metadata?.isCompacted) continue;
        if (msg.metadata?.isCompactionIndicator) {
            // A summary with nothing measured after it: the usage-based
            // check has no anchor unless the summary came from a live turn.
            if (msg.id !== rows[lastCompactionIndex]?.id || !liveTurnMessageId) {
                lastAssistantIsSummary = true;
                break;
            }
            continue;
        }
        if (msg.role === 'assistant') {
            const usage = msg.metadata?.usage as { inputTokens?: number; outputTokens?: number; cachedInputTokens?: number } | undefined;
            const generatedOnCurrentContext = lastCompactionIndex === -1 || i > lastCompactionIndex || msg.id === liveTurnMessageId;
            if (usage?.inputTokens && generatedOnCurrentContext) {
                lastAssistantUsage = {
                    inputTokens: usage.inputTokens,
                    outputTokens: usage.outputTokens ?? 0,
                    cacheReadTokens: usage.cachedInputTokens ?? 0,
                };
                lastAssistantUsageMessageId = msg.uiId;
            }
            break;
        }
    }

    const estimatedCurrentCount = estimateTotalContextTokens(systemPrompt, messagesWithMemory) + toolDefinitionTokens;
    let wireRatio = input.wireRatio;

    // Avoid repeating the previous usage-based compaction immediately after a summary,
    // but still honor the current request estimate. A large new user message or injected
    // context can exceed the threshold even when the last assistant message is a summary.
    if (lastAssistantIsSummary && !lastAssistantUsage) {
        const usagePercent = ((estimatedCurrentCount * wireRatio) / contextWindow) * 100;
        shouldDoCompact = usagePercent >= threshold;

        if (shouldDoCompact) {
            logs.push({
                level: 'log',
                text:
                    `[AutoCompact] Current request exceeds threshold after summary: ${usagePercent.toFixed(1)}% >= ${threshold}%, ` +
                    `estimatedCurrentTokens=${estimatedCurrentCount}, contextWindow=${contextWindow}`,
            });
        } else {
            logs.push({ level: 'log', text: '[AutoCompact] Skipping pre-request check: last assistant message is already a compaction summary' });
        }
    } else if (lastAssistantUsage) {
        // Use actual API token count with threshold check, adjusted for any
        // images removed/restored in "Images in context" since that usage was recorded.
        const rawCount = computeTotalContextTokens(lastAssistantUsage.inputTokens, lastAssistantUsage.outputTokens, lastAssistantUsage.cacheReadTokens);
        const imageDelta = typeof input.excludedImageTokenDelta === 'number' && Number.isFinite(input.excludedImageTokenDelta) ? input.excludedImageTokenDelta : 0;
        const count = Math.max(0, rawCount + imageDelta);
        // The previous assistant usage is accurate, but it does not include
        // the current user message, dynamic context, memory injection, or
        // prompt growth for this turn. Anchor on the measured usage and add
        // an estimate of only what was appended since that request; the
        // pure heuristic over-counts prose and tool output by 10-30%, which
        // used to trigger a whole compaction (and a summary call) on a
        // request the provider would have accepted with room to spare.
        const crossModel = Boolean(input.crossModelFamily);
        const anchorIndex = lastAssistantUsageMessageId ? messagesWithMemory.findIndex(message => message.id === lastAssistantUsageMessageId) : -1;
        const appendedSinceMeasured = anchorIndex >= 0 ? messagesWithMemory.slice(anchorIndex + 1) : undefined;
        if (anchorIndex >= 0) {
            if (crossModel) {
                // Previous usage came from another tokenizer family (e.g. Gemini -> Claude);
                // do not carry the old family's wire/estimate ratio into the new model.
                wireRatio = 1;
            } else {
                // The same request both ways: the provider's count vs our estimate
                // of the rows it carried plus the prompt and tool definitions.
                const estimatedAtAnchor = estimateTotalContextTokens('', messagesWithMemory.slice(0, anchorIndex + 1)) + fixedOverheadTokens;
                wireRatio = wireToEstimateRatio(count, estimatedAtAnchor);
                rememberWireRatio = true;
            }
        } else if (crossModel) {
            wireRatio = 1;
        }
        let effectiveCount = appendedSinceMeasured ? count + estimateTotalContextTokens('', appendedSinceMeasured) + 50 : Math.max(count, estimatedCurrentCount);
        if (crossModel) {
            // Switching to a denser tokenizer (e.g. Gemini -> Claude on CJK/logs)
            // can expand token counts ~1.5x; honor the heuristic estimate when it
            // exceeds the old model's stored count (Discord: iamguantik).
            effectiveCount = Math.max(effectiveCount, estimatedCurrentCount);
        }
        const usagePercent = (effectiveCount / contextWindow) * 100;

        // Trigger compaction if usage exceeds threshold
        shouldDoCompact = usagePercent >= threshold;

        // Anti-thrash: this usage is the REAL size of the request that ran
        // AFTER the previous compaction. If it is still over the threshold,
        // compaction cannot bring this thread under — the steady state
        // (system prompt + tools + kept turns + summary) is simply bigger
        // than threshold% of this window. Re-compacting every send only
        // burns an LLM call and flashes "Compacting…" at the user.
        if (input.thrash === 'verify') {
            if ((count / contextWindow) * 100 >= threshold) {
                thrashUpdate = 'suspended';
                shouldDoCompact = false;
                logs.push({
                    level: 'warn',
                    text:
                        `[AutoCompact] Post-compaction usage is still ${((count / contextWindow) * 100).toFixed(1)}% >= ${threshold}% — ` +
                        `steady-state context exceeds the threshold for this window; suspending usage-triggered auto-compaction for thread ${input.threadId}`,
                });
            } else {
                thrashUpdate = 'delete';
            }
        } else if (input.thrash === 'suspended') {
            // Recover only when usage falls CLEARLY below the threshold
            // (something structural changed: turns deleted, bigger window,
            // manual compact, smaller prompt).
            if (usagePercent < threshold - 10) {
                thrashUpdate = 'delete';
            } else {
                shouldDoCompact = false;
            }
        }

        logs.push({
            level: 'log',
            text:
                `[AutoCompact] Pre-request check: ${usagePercent.toFixed(1)}% of ${contextWindow} ` +
                `(measured ${count} from ${lastAssistantUsageMessageId ?? 'last assistant'}` +
                (appendedSinceMeasured ? ` + ${appendedSinceMeasured.length} appended message(s)` : ', no anchor in this request') +
                `; heuristic ${estimatedCurrentCount}, wire/estimate ${wireRatio.toFixed(2)}); threshold ${threshold}%${shouldDoCompact ? ' exceeded' : ''}`,
        });
    } else {
        // No previous usage data, fall back to character-based estimation with threshold
        shouldDoCompact = shouldCompact(systemPrompt, messagesWithMemory, contextWindow, threshold);
    }

    // Churn guard: right after a compaction the history may hold nothing
    // meaningfully compactable (e.g. only the summary + the current turn).
    // Re-running compaction then just flashes a new "Context Compacted"
    // result at the user on every send without freeing any tokens.
    if (shouldDoCompact) {
        const prospectiveTarget = compactionTargetTokenLimit(contextWindow, fixedOverheadTokens, wireRatio);
        const prospectiveKeepIndex = getBudgetAwareKeepIndex(messagesWithMemory, input.configuredKeepRecentMessages, prospectiveTarget);
        // A thread whose very first turn is one giant agentic assistant row
        // has keepIndex 0 but IS compactable inside that row (PM-248); only
        // skip when compactContext itself would have nothing to fold.
        if (prospectiveKeepIndex <= 0 && !findWithinTurnPartSplit(messagesWithMemory, prospectiveKeepIndex, prospectiveTarget)) {
            shouldDoCompact = false;
            logs.push({ level: 'log', text: '[AutoCompact] Skipping: nothing compactable before the keep boundary' });
        }
    }

    return { shouldCompact: shouldDoCompact, wireRatio, rememberWireRatio, thrash: thrashUpdate, logs };
}

let goServer: { base: string; secret: string } | null = null;

export function useGoTurnCompactDecide(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

function validDecision(r: unknown): r is TurnCompactDecision {
    const d = r as TurnCompactDecision | null;
    return (
        !!d &&
        typeof d.shouldCompact === 'boolean' &&
        typeof d.wireRatio === 'number' &&
        typeof d.rememberWireRatio === 'boolean' &&
        (d.thrash === 'keep' || d.thrash === 'suspended' || d.thrash === 'delete') &&
        Array.isArray(d.logs) &&
        d.logs.every(l => !!l && (l.level === 'log' || l.level === 'warn') && typeof l.text === 'string')
    );
}

/** The decision, made in Go when it decides the same, else here. */
export async function decideTurnStartCompaction(input: TurnCompactDecideInput): Promise<TurnCompactDecision> {
    const server = goServer;
    let decision: TurnCompactDecision | null = null;
    if (server) {
        const body = JSON.stringify(input);
        // JSON.stringify escapes a lone surrogate; Go's decoding would replace it.
        if (!/\\ud[89a-f][0-9a-f]{2}/i.test(body)) {
            try {
                const res = await fetch(server.base + '/__alma_go/turn/compact-decide', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
                    body,
                });
                if (!res.ok) throw new Error(`HTTP ${res.status}`);
                const answer = (await res.json()) as { result?: unknown; fallback?: string };
                if (validDecision(answer.result)) decision = answer.result;
                else console.warn('[GoTurnCompactDecide] fallback:', answer.fallback);
            } catch (err) {
                console.warn('[GoTurnCompactDecide] bridge failed:', err instanceof Error ? err.message : err);
            }
        }
    }
    decision ??= decideTurnStartCompactionInNode(input);
    for (const line of decision.logs) {
        if (line.level === 'warn') console.warn(line.text);
        else console.log(line.text);
    }
    return decision;
}
