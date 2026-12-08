/** What a herdr agent has spent since a time, from its session file (Claude Code; Codex's token counts). */
import fs from 'fs';
import type { ModelPricing, TokenUsage } from '../model-capabilities';

export type PriceOf = (model: string) => ModelPricing | undefined;
export type CostOf = (u: TokenUsage, p: ModelPricing | undefined) => { totalCost: number };

const MAX_BYTES = 64 * 1024 * 1024;
const n = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) && v > 0 ? v : 0);

/** Sums the session's usage records at or after `since` (ms); null when the file is not one we read. */
export function sessionCost(file: string, since: number, price: PriceOf, cost: CostOf): number | null {
    let text: string;
    try {
        const st = fs.statSync(file);
        if (st.size > MAX_BYTES) return null;
        text = fs.readFileSync(file, 'utf8');
    } catch {
        return null;
    }
    let total = 0;
    let seen = false;
    let codexModel = '';
    const counted = new Set<string>();
    for (const line of text.split('\n')) {
        if (!line.includes('usage') && !line.includes('token_count') && !line.includes('turn_context')) continue;
        let e: Record<string, any>;
        try {
            e = JSON.parse(line);
        } catch {
            continue;
        }
        const at = typeof e.timestamp === 'string' ? Date.parse(e.timestamp) : NaN;
        // Codex: turn_context names the model; token_count carries the turn's usage.
        if (e.type === 'turn_context' && typeof e.payload?.model === 'string') codexModel = e.payload.model;
        if (e.type === 'event_msg' && e.payload?.type === 'token_count') {
            const u = e.payload?.info?.last_token_usage;
            if (!u || !(at >= since)) continue;
            seen = true;
            const cached = n(u.cached_input_tokens);
            total += cost({ inputTokens: Math.max(0, n(u.input_tokens) - cached), outputTokens: n(u.output_tokens), cachedInputTokens: cached }, price(codexModel)).totalCost;
            continue;
        }
        // Claude Code: one assistant record per content block, the same message id and usage on each.
        const m = e.message;
        if (e.type !== 'assistant' || !m?.usage || !(at >= since)) continue;
        const id = typeof m.id === 'string' ? m.id : '';
        if (id) {
            if (counted.has(id)) continue;
            counted.add(id);
        }
        seen = true;
        const u = m.usage;
        total += cost(
            {
                inputTokens: n(u.input_tokens),
                outputTokens: n(u.output_tokens),
                cachedInputTokens: n(u.cache_read_input_tokens),
                cacheWriteInputTokens: n(u.cache_creation_input_tokens),
            },
            price(typeof m.model === 'string' ? m.model : '')
        ).totalCost;
    }
    return seen ? total : null;
}
