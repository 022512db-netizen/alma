/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * Agent Operation Tracing — first-class, non-droppable execution traces.
 *
 * Motivation (postmortem, 2026-06-10): the turn-end reason ("why did this turn
 * stop?") used to be captured only in a fragile post-generation tail that awaited
 * `result.steps` with a 5s timeout. Under a huge context that await blew its
 * budget, so the single most important diagnostic silently vanished and the
 * message metadata was left as `{}`. We could not even tell end_turn from a
 * max-tokens cutoff after the fact, because the data was never recorded.
 *
 * The fix is structural: tracing is a side-effect of streaming, not a bolt-on.
 *   - The op row is created the instant a generation starts (status 'running',
 *     reason 'unrecorded', source 'pending').
 *   - Each step's REAL provider finish reason + usage is written from the AI SDK
 *     `onStepFinish` callback, which fires from inside the stream machinery and
 *     does not depend on the post-gen await.
 *   - finalize() stamps the terminal status from onFinish / onAbort / onError.
 *
 * Result: a turn can never end with a silently empty record. Worst case the row
 * stays `unrecorded`, which is itself an honest, queryable finding.
 *
 * Every DB call here is wrapped so a tracing failure can never break chat.
 */

import { databaseService } from '../database-sqlite';
import type { AgentOpTrace, AgentOpTraceStep, AgentOpTraceStatus, NewAgentOpTrace, TurnEndReasonSource } from '../database-schema';
import { normalizeTraceProviderId, normalizeTurnEndReason } from './traceIdentity';
import { formatCauseChain } from '../tools/taskManager';

const SENTINEL_UNRECORDED = 'unrecorded';

export type TraceSurface = 'chat' | 'subagent';

interface OpState {
    messageId: string;
    threadId: string;
    startedAtMs: number;
    lastTickMs: number;
    seq: number; // monotonic step counter (survives SDK step-number resets across retries)
    errored: boolean;
    // last authoritative finish reason observed from a step (undefined until first step)
    liveReason?: string;
    liveReasonNormalized?: string;
    // running tallies
    inputTokens: number;
    outputTokens: number;
    cachedInputTokens: number;
    cacheWriteInputTokens: number;
    reasoningTokens: number;
    totalTokens: number;
    contextTokens: number;
    providerResponseId?: string;
}

function num(v: unknown): number {
    return typeof v === 'number' && Number.isFinite(v) ? v : 0;
}

function opIdFor(messageId: string): string {
    return `op_${messageId}`;
}

class AgentTracingService {
    private ops = new Map<string, OpState>();
    // Ids whose terminal state has been stamped, so finalize() is safe to call
    // from multiple terminal hooks (onFinish / onAbort / onError / post-gen backstop).
    private finalized = new Set<string>();
    // go-bridge(turn-trace): ops a Go turn starts, steps and finalizes itself
    // (server-go/internal/turns/trace.go). Node holds no OpState for them; the
    // paths that still finalize them here (the error path, a stop, the retry
    // shell's backstop) read what finalize needs from the op row instead.
    private external = new Map<string, { messageId: string; threadId: string }>();

    /** go-bridge(turn-trace): a Go turn owns this op (no Node start/recordStep). */
    markExternal(messageId: string, threadId: string): void {
        const id = opIdFor(messageId);
        this.finalized.delete(id);
        this.external.set(id, { messageId, threadId });
    }

    /** go-bridge(turn-trace): Go finalized this op; the first terminal hook won. */
    forgetExternal(messageId: string): void {
        const id = opIdFor(messageId);
        if (!this.external.delete(id)) return;
        this.finalized.add(id);
    }

    /** Stable op id for a message (so callers can fetch without holding state). */
    opId(messageId: string): string {
        return opIdFor(messageId);
    }

    /**
     * Begin (or re-attach to) a trace for a generation turn. Idempotent on op id:
     * if a row already exists it is left untouched, but in-memory timing state is
     * (re)initialised so retries within the same turn keep appending steps.
     */
    start(params: { messageId: string; threadId: string; surface?: TraceSurface; model?: string | null; providerId?: string | null }): string {
        const { messageId, threadId, surface = 'chat', model = null } = params;
        // Normalised here rather than at each call site: the chat path passes
        // Alma's own id and the subagent path passed the AI SDK's label, and a
        // field that is grouped by has to mean one thing regardless of who wrote it.
        const providerId = normalizeTraceProviderId(params.providerId);
        const id = opIdFor(messageId);
        const now = Date.now();
        const existing = this.ops.get(id);
        if (!existing) {
            this.finalized.delete(id);
            // Re-attach: if this op already has a DB row with steps (a retry or
            // continuation re-starting the SAME message id after finalize
            // cleaned the in-memory state), seed the counters from the row.
            // Starting from zero here CLOBBERED the summary — field report: 19
            // step rows in the DB while the op row said step_count=2 with only
            // the post-restart tokens, because the reset seq also collided the
            // step ids of the first two new steps.
            let seed: Partial<OpState> = {};
            try {
                const row = databaseService.getAgentOpTrace(id);
                if (row) {
                    seed = {
                        seq: row.stepCount ?? 0,
                        inputTokens: row.inputTokens ?? 0,
                        outputTokens: row.outputTokens ?? 0,
                        cachedInputTokens: row.cachedInputTokens ?? 0,
                        cacheWriteInputTokens: row.cacheWriteInputTokens ?? 0,
                        reasoningTokens: row.reasoningTokens ?? 0,
                        totalTokens: row.totalTokens ?? 0,
                        contextTokens: row.contextTokens ?? 0,
                    };
                }
            } catch {
                /* best effort — a fresh op simply starts at zero */
            }
            this.ops.set(id, {
                messageId,
                threadId,
                startedAtMs: now,
                lastTickMs: now,
                seq: 0,
                errored: false,
                inputTokens: 0,
                outputTokens: 0,
                cachedInputTokens: 0,
                cacheWriteInputTokens: 0,
                reasoningTokens: 0,
                totalTokens: 0,
                contextTokens: 0,
                ...seed,
            });
        }
        const nowIso = new Date().toISOString();
        databaseService.createAgentOpTrace({
            id,
            messageId,
            threadId,
            surface,
            model,
            providerId,
            status: 'running',
            turnEndReason: SENTINEL_UNRECORDED,
            turnEndReasonSource: 'pending',
            startedAt: nowIso,
            createdAt: nowIso,
            updatedAt: nowIso,
        });
        return id;
    }

    /**
     * Record one finished step. Called from `onStepFinish`. This is the
     * authoritative, non-droppable capture point: it writes the step row and
     * advances the op row's tallies + turn-end reason from the real provider data.
     */
    recordStep(messageId: string, stepResult: any): void {
        const id = opIdFor(messageId);
        const state = this.ops.get(id);
        if (!state) return; // start() was never called — refuse to guess
        try {
            const now = Date.now();
            const durationMs = Math.max(0, now - state.lastTickMs);
            state.lastTickMs = now;
            state.seq += 1;

            const usage = stepResult?.usage ?? {};
            const inputTokens = num(usage.inputTokens);
            const outputTokens = num(usage.outputTokens);
            // AI SDK 7 nests cache/reasoning counts under inputTokenDetails /
            // outputTokenDetails; the flat cachedInputTokens/reasoningTokens
            // fields are the pre-7 shape. Reading only the flat fields recorded
            // 0 cached tokens for every openai-compatible step (the chat path's
            // message metadata already reads the nested shape, so the trace
            // ledger disagreed with it).
            const cachedInputTokens = num(usage.cachedInputTokens) || num(usage.inputTokenDetails?.cacheReadTokens);
            const reasoningTokens = num(usage.reasoningTokens) || num(usage.outputTokenDetails?.reasoningTokens);
            const totalTokens = num(usage.totalTokens) || inputTokens + outputTokens;
            // Anthropic cache-write tokens live in provider metadata (best-effort);
            // AI SDK 7 also surfaces them as inputTokenDetails.cacheWriteTokens.
            const cacheWriteInputTokens =
                num(stepResult?.providerMetadata?.anthropic?.cacheCreationInputTokens) || num(usage.inputTokenDetails?.cacheWriteTokens);

            const toolCalls: any[] = Array.isArray(stepResult?.toolCalls) ? stepResult.toolCalls : [];
            const toolNames = toolCalls.map(tc => tc?.toolName).filter((n: unknown): n is string => typeof n === 'string');
            const stepType = toolCalls.length > 0 ? 'call_tool' : 'call_llm';
            const rawFinishReason: string | undefined = stepResult?.rawFinishReason ?? undefined;
            const finishReason: string | undefined = stepResult?.finishReason ?? undefined;
            const responseId: string | undefined = stepResult?.response?.id ?? undefined;
            const text: string = typeof stepResult?.text === 'string' ? stepResult.text : '';
            const warnings: string[] | undefined = Array.isArray(stepResult?.warnings)
                ? stepResult.warnings.map((w: any) => (typeof w === 'string' ? w : (w?.message ?? JSON.stringify(w)))).filter(Boolean)
                : undefined;

            const nowIso = new Date().toISOString();
            databaseService.insertAgentOpTraceStep({
                id: `${id}__${state.seq}`,
                opId: id,
                messageId: state.messageId,
                threadId: state.threadId,
                seq: state.seq,
                stepNumber: num(stepResult?.stepNumber),
                stepType,
                rawFinishReason: rawFinishReason ?? null,
                finishReason: finishReason ?? null,
                inputTokens,
                outputTokens,
                cachedInputTokens,
                cacheWriteInputTokens,
                reasoningTokens,
                totalTokens,
                toolCallCount: toolCalls.length,
                toolNames: toolNames.length > 0 ? toolNames : null,
                textPreview: text ? text.slice(0, 200) : null,
                warnings: warnings && warnings.length > 0 ? warnings : null,
                providerResponseId: responseId ?? null,
                durationMs,
                createdAt: nowIso,
            });

            // Advance tallies. inputTokens of the latest step ≈ full context size.
            state.inputTokens += inputTokens;
            state.outputTokens += outputTokens;
            state.cachedInputTokens += cachedInputTokens;
            state.cacheWriteInputTokens += cacheWriteInputTokens;
            state.reasoningTokens += reasoningTokens;
            state.totalTokens += totalTokens;
            state.contextTokens = inputTokens || state.contextTokens;
            if (responseId) state.providerResponseId = responseId;

            // The reason from a step is authoritative. Prefer the raw provider
            // string; fall back to the normalized one only if raw is absent.
            const reason = rawFinishReason ?? finishReason;
            if (reason) {
                state.liveReason = reason;
                state.liveReasonNormalized = finishReason;
            }

            databaseService.updateAgentOpTrace(id, {
                stepCount: state.seq,
                inputTokens: state.inputTokens,
                outputTokens: state.outputTokens,
                cachedInputTokens: state.cachedInputTokens,
                cacheWriteInputTokens: state.cacheWriteInputTokens,
                reasoningTokens: state.reasoningTokens,
                totalTokens: state.totalTokens,
                contextTokens: state.contextTokens,
                providerResponseId: state.providerResponseId ?? null,
                durationMs: Math.max(0, now - state.startedAtMs),
                ...(reason
                    ? {
                          turnEndReason: normalizeTurnEndReason(reason) ?? reason,
                          turnEndReasonNormalized: normalizeTurnEndReason(finishReason) ?? finishReason ?? null,
                          turnEndReasonSource: 'step' as TurnEndReasonSource,
                      }
                    : {}),
            });
        } catch (err) {
            console.error('[Trace] recordStep failed:', err);
        }
    }

    /** Record an error against the op (from `onError`). Does not finalize. */
    recordError(messageId: string, error: unknown): void {
        const id = opIdFor(messageId);
        const state = this.ops.get(id);
        if (state) state.errored = true;
        try {
            const e: any = error;
            // The cause chain is often the ONLY diagnostic content: undici
            // reports every mid-body death as bare 'TypeError: terminated' and
            // hides the real reason (body timeout / socket closed / abort
            // reason) in `.cause`. Losing it here cost a field investigation.
            // And a non-Error object must never collapse to '[object Object]'
            // (field report: an op's only recorded error was that literal).
            const base =
                typeof e?.message === 'string' && e.message
                    ? e.message
                    : (() => {
                          try {
                              const s = JSON.stringify(error);
                              return s && s !== '{}' ? s : String(error);
                          } catch {
                              return String(error);
                          }
                      })();
            databaseService.updateAgentOpTrace(id, {
                errorName: typeof e?.name === 'string' && e.name ? e.name : (e?.constructor?.name ?? 'Error'),
                errorMessage: `${base}${formatCauseChain(error)}`.slice(0, 2000),
            });
        } catch (err) {
            console.error('[Trace] recordError failed:', err);
        }
    }

    /**
     * Finalize every op of a thread still open in memory. The retry loop's
     * backstop: each failed attempt spins up a NEW op for its replacement, and
     * without this the failed attempt's op sat 'running'/'unrecorded' forever
     * (field report: two zero-step ops with AI_RetryError recorded but
     * status=running ten minutes later). Idempotent per op via finalize().
     */
    finalizeOpenOpsForThread(
        threadId: string,
        params: { status: AgentOpTraceStatus; fallbackReason?: string; fallbackSource?: TurnEndReasonSource; errorName?: string; errorMessage?: string }
    ): void {
        // Subagent ops (sub_*) are excluded: a background subagent legitimately
        // outlives a failed parent attempt and finalizes through its own hooks.
        const open = [...this.ops.values()].filter(st => st.threadId === threadId && !st.messageId.startsWith('sub_'));
        for (const st of open) {
            this.finalize(st.messageId, params);
        }
        for (const ext of [...this.external.values()]) {
            if (ext.threadId === threadId && !ext.messageId.startsWith('sub_')) this.finalize(ext.messageId, params);
        }
    }

    /**
     * Stamp the terminal state. Called from onFinish ('completed'), onAbort
     * ('aborted'), the error path ('error'), or the post-gen finally as a
     * backstop. The turn-end reason is taken from the steps if any were recorded;
     * `fallbackReason`/`fallbackSource` only fill the gap when no step ever ran
     * (e.g. the request errored before the first token). Cleans up in-memory
     * state — the durable truth lives in the DB row from here on.
     */
    finalize(
        messageId: string,
        params: {
            status: AgentOpTraceStatus;
            fallbackReason?: string;
            fallbackReasonNormalized?: string;
            fallbackSource?: TurnEndReasonSource;
            errorName?: string;
            errorMessage?: string;
        }
    ): void {
        const id = opIdFor(messageId);
        if (this.finalized.has(id)) return; // first terminal hook wins
        this.finalized.add(id);
        let state: Pick<OpState, 'startedAtMs' | 'errored' | 'liveReason'> | undefined = this.ops.get(id);
        if (!state && this.external.delete(id)) {
            // go-bridge(turn-trace): Go's op. The row is the state: a row Go (or
            // an earlier hook) already stamped is final, as `finalized` is here.
            const row = databaseService.getAgentOpTrace(id);
            if (!row || row.status !== 'running') return;
            state = {
                startedAtMs: Date.parse(row.startedAt),
                errored: !!row.errorName,
                liveReason: row.turnEndReasonSource === 'step' ? row.turnEndReason : undefined,
            };
        }
        try {
            const now = Date.now();
            const startedAtMs = state?.startedAtMs ?? now;
            // Don't downgrade a recorded error to completed.
            const status: AgentOpTraceStatus = state?.errored && params.status === 'completed' ? 'error' : params.status;

            const patch: Partial<NewAgentOpTrace> = {
                status,
                endedAt: new Date().toISOString(),
                durationMs: Math.max(0, now - startedAtMs),
            };

            const hasStepReason = !!state?.liveReason;
            if (hasStepReason) {
                // Already written by recordStep with source 'step'; leave it.
            } else if (params.fallbackReason) {
                patch.turnEndReason = params.fallbackReason;
                patch.turnEndReasonNormalized = params.fallbackReasonNormalized ?? null;
                patch.turnEndReasonSource = (params.fallbackSource ?? 'finish') as TurnEndReasonSource;
            } else {
                // Genuinely no reason ever observed. Be honest about it.
                patch.turnEndReason = SENTINEL_UNRECORDED;
                patch.turnEndReasonSource = (params.fallbackSource ?? 'unrecorded') as TurnEndReasonSource;
            }
            if (params.errorName) patch.errorName = params.errorName;
            if (params.errorMessage) patch.errorMessage = params.errorMessage.slice(0, 2000);

            databaseService.updateAgentOpTrace(id, patch);
        } catch (err) {
            console.error('[Trace] finalize failed:', err);
        } finally {
            this.ops.delete(id);
        }
    }

    /**
     * The authoritative turn-end reason for a turn, for callers that want to
     * stamp it elsewhere (e.g. message metadata) without depending on the post-gen
     * `result.steps` await. Returns undefined when no real reason was recorded
     * (never the 'unrecorded' sentinel). In-memory first, DB as fallback.
     */
    getLiveTurnEndReason(messageId: string): { raw: string; normalized?: string } | undefined {
        const id = opIdFor(messageId);
        const state = this.ops.get(id);
        if (state?.liveReason) return { raw: state.liveReason, normalized: state.liveReasonNormalized };
        const row = databaseService.getAgentOpTrace(id);
        if (row && row.turnEndReasonSource !== 'pending' && row.turnEndReason !== SENTINEL_UNRECORDED) {
            return { raw: row.turnEndReason, normalized: row.turnEndReasonNormalized ?? undefined };
        }
        return undefined;
    }

    /** Full trace (op + steps) by message id or op id. */
    getOperation(messageOrOpId: string): { op: AgentOpTrace; steps: AgentOpTraceStep[] } | undefined {
        const id = messageOrOpId.startsWith('op_') ? messageOrOpId : opIdFor(messageOrOpId);
        const op = databaseService.getAgentOpTrace(id) ?? databaseService.getAgentOpTraceByMessageId(messageOrOpId);
        if (!op) return undefined;
        return { op, steps: databaseService.getAgentOpTraceSteps(op.id) };
    }

    getThreadOperations(threadId: string, limit = 100): AgentOpTrace[] {
        return databaseService.getThreadAgentOpTraces(threadId, limit);
    }

    /**
     * Render a trace as an ASCII tree (the article's "Agent Operation" view).
     * Handy for CLI/debug and the trace API's `?format=tree`.
     */
    formatTree(messageOrOpId: string): string {
        const found = this.getOperation(messageOrOpId);
        if (!found) return `(no trace for ${messageOrOpId})`;
        const { op, steps } = found;
        const k = (n: number) => (n >= 1000 ? `${(n / 1000).toFixed(1)}k` : `${n}`);
        const lines: string[] = [];
        lines.push(`Agent Operation ${op.id} ${op.model ?? '?'} ${op.stepCount} steps ${(op.durationMs / 1000).toFixed(1)}s [${op.status}]`);
        steps.forEach((s, i) => {
            const last = i === steps.length - 1;
            const branch = last ? '└─' : '├─';
            const cont = last ? '  ' : '│ ';
            lines.push(`${branch} Step ${s.seq} [${s.stepType}] ${(s.durationMs / 1000).toFixed(1)}s`);
            const cacheNote = s.inputTokens > 0 ? ` cache:${Math.round((s.cachedInputTokens / s.inputTokens) * 100)}%` : '';
            lines.push(`${cont} ├─ LLM in:${k(s.inputTokens)} out:${k(s.outputTokens)} tokens${cacheNote}`);
            if (s.toolNames && s.toolNames.length > 0) {
                lines.push(`${cont} ├─ → ${s.toolCallCount} tool_calls: [${s.toolNames.join(', ')}]`);
            }
            const reason = s.rawFinishReason ? ` (${s.rawFinishReason})` : '';
            if (s.textPreview) {
                lines.push(`${cont} └─ Output ${s.textPreview.replace(/\s+/g, ' ').slice(0, 80)}${reason}`);
            } else if (reason) {
                lines.push(`${cont} └─${reason}`);
            }
        });
        lines.push(
            `   done turnEndReason=${op.turnEndReason} (${op.turnEndReasonSource}) tokens=${k(op.totalTokens)} ctx=${k(op.contextTokens)}` +
                (op.errorMessage ? ` error="${op.errorMessage.slice(0, 120)}"` : '')
        );
        return lines.join('\n');
    }
}

export const agentTracingService = new AgentTracingService();
