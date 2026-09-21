/**
 * Thinking levels a model offers when its provider does not say.
 *
 * Plugin catalogs (Codex, Cursor) list levels per model and DeepSeek folds to
 * low/high/max; every other provider falls back to the composer's standard
 * low…xhigh scale. That hid Max for gpt-5.6-* / gpt-6-* served through the
 * OpenAI API, a relay or a custom OpenAI-compatible endpoint, although the
 * backend accepts `reasoning_effort: "max"` for them (the Codex catalog lists
 * max for every one of them). Ultra is deliberately NOT inferred: it is a
 * Codex client preset, not a wire value, and a plain endpoint rejects it — the
 * Codex plugin de-sugars it to max itself.
 */

const MAX_EFFORT_LEVELS = ['low', 'medium', 'high', 'xhigh', 'max'] as const;

/** gpt-5.6, gpt-5.6-terra, openai/gpt-5.6-sol, gpt-6-astra, gpt-6.1 … (a vendor prefix is allowed). */
const MAX_EFFORT_MODEL_PATTERN = /(?:^|\/)gpt-(?:5\.(?:[6-9]|\d{2,})|[6-9]|\d{2,})(?:[.\-_]|$)/i;

export function inferReasoningLevels(modelId: string | null | undefined): string[] | undefined {
    if (!modelId) return undefined;
    return MAX_EFFORT_MODEL_PATTERN.test(modelId.trim()) ? [...MAX_EFFORT_LEVELS] : undefined;
}

/** Spread helper: `{ reasoningLevels }` when inferred, `{}` otherwise. */
export function withInferredReasoningLevels(modelId: string | null | undefined): { reasoningLevels?: string[] } {
    const reasoningLevels = inferReasoningLevels(modelId);
    return reasoningLevels ? { reasoningLevels } : {};
}
