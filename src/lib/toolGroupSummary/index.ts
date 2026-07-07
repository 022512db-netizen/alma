// Deterministic, i18n-driven intent summary for a group of tool calls.
//
// Pipeline: normalized tools → atoms (extract) → decision (select) → text (templates).
// Pure & framework-agnostic. Used as the instant placeholder + offline fallback
// under the model-generated group title.

import { extractAtom } from './extract';
import { selectSummary } from './select';
import { renderTemplate } from './templates';
import type { ComputeSummaryCtx, NormalizedToolCall, ToolGroupSummary, TranslateFn } from './types';

export * from './types';

/** Compute the summary decision for a group of tool calls (pure, no i18n). */
export function computeToolGroupSummary(tools: NormalizedToolCall[], ctx: ComputeSummaryCtx = {}): ToolGroupSummary {
    const atoms = tools.map(tool => extractAtom(tool, !!ctx.isStreaming));
    const { decision, status } = selectSummary(atoms, ctx);
    return { decision, status, isFallback: decision.kind === 'fallback' };
}

/** Render a computed summary to display text using an i18n translate fn. */
export function renderToolGroupSummary(summary: ToolGroupSummary, t: TranslateFn): string {
    return renderTemplate(t, summary.decision, summary.status);
}

/** Convenience: compute + render in one call. */
export function summarizeToolGroup(tools: NormalizedToolCall[], t: TranslateFn, ctx: ComputeSummaryCtx = {}): string {
    return renderToolGroupSummary(computeToolGroupSummary(tools, ctx), t);
}

/**
 * Stable identity for a group of tool calls, derived from the ordered tool-call
 * ids. Same ids in the same order → same key, so a persisted model summary is
 * reused forever (across reloads) and generation is de-duplicated server-side.
 * Non-cryptographic (FNV-1a); collisions are irrelevant for a cache key.
 */
export function toolGroupSegmentKey(toolCallIds: string[]): string {
    const joined = toolCallIds.join('|');
    let h = 0x811c9dc5;
    for (let i = 0; i < joined.length; i++) {
        h ^= joined.charCodeAt(i);
        h = Math.imul(h, 0x01000193);
    }
    return (h >>> 0).toString(16).padStart(8, '0');
}
