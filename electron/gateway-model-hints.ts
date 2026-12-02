/**
 * Capability hints an OpenAI-compatible gateway puts on its own /models list.
 *
 * Custom providers used to keep only each item's `id` and look the rest up on
 * models.dev, which does not know a gateway's own model names — so a gateway
 * such as magpie (`reasoning: true`, `supported_reasoning_levels`) or LiteLLM
 * served models with no thinking-effort control and a guessed context window.
 * The gateway describes the endpoint Alma actually talks to, so what it says
 * wins over the lookup. A hint that is absent (or a `reasoning: false`, which
 * many gateways emit when they simply do not know) never takes a capability away.
 */
import type { ModelCapabilities } from './model-capabilities';
import { atMagpieGateway } from './provider-icon';

/**
 * Magpie lists the image models it draws with (gpt-image-*, seedream, …) only
 * to a client that asks for them with this header, as `kind: "image"` items;
 * without it the list holds chat models alone, so a search for "gpt image" in
 * the Magpie provider found nothing.
 */
export const MAGPIE_DRAWERS_HEADER = 'X-Magpie-Drawers';

/** The extra headers a /models fetch sends to a provider that is Magpie (here, or another one's gateway key). */
export function gatewayListHeaders(p: { id?: string | null; baseURL?: string | null; apiKey?: string | null }): Record<string, string> {
    const magpie = p.id === 'magpie' || atMagpieGateway(p.baseURL) || !!p.apiKey?.trim().startsWith('sk-magpie-');
    return magpie ? { [MAGPIE_DRAWERS_HEADER]: '1' } : {};
}

/** A gateway item that draws: Magpie's `kind: "image"`, or output modalities holding image. */
function drawsImages(m: Record<string, unknown>): boolean {
    if (m.kind === 'image') return true;
    const out = (m.modalities as { output?: unknown } | undefined)?.output ?? m.output_modalities;
    return Array.isArray(out) && out.includes('image');
}

/** The levels the composer knows, low → high; anything else a gateway lists is dropped. */
const KNOWN_LEVELS = ['low', 'medium', 'high', 'xhigh', 'max'];

function positive(...values: unknown[]): number | undefined {
    for (const v of values) if (typeof v === 'number' && Number.isFinite(v) && v > 0) return v;
    return undefined;
}

/** `["low","high"]` or Codex-style `[{ effort: "low" }, …]`. */
function levelsOf(raw: unknown): string[] {
    if (!Array.isArray(raw)) return [];
    const listed = new Set(
        raw
            .map(l => (typeof l === 'string' ? l : l && typeof l === 'object' ? (l as { effort?: unknown }).effort : undefined))
            .filter((l): l is string => typeof l === 'string')
    );
    return KNOWN_LEVELS.filter(l => listed.has(l));
}

/** `["priority"]` or Codex-style `[{ id: "priority" }, …]` (magpie's `service_tiers`). */
function tiersOf(raw: unknown): string[] {
    if (!Array.isArray(raw)) return [];
    const out: string[] = [];
    for (const t of raw) {
        const id = typeof t === 'string' ? t : t && typeof t === 'object' ? (t as { id?: unknown }).id : undefined;
        if (typeof id === 'string' && id && !out.includes(id)) out.push(id);
    }
    return out;
}

export function applyGatewayModelHints(base: ModelCapabilities, item: unknown): ModelCapabilities {
    if (!item || typeof item !== 'object') return base;
    const m = item as Record<string, unknown>;
    const levels = levelsOf(m.supported_reasoning_levels ?? m.reasoning_levels);
    const reasoning = base.reasoning === true || m.reasoning === true || m.supports_reasoning === true || levels.length > 0;
    const contextWindow = positive(m.context_window, m.context_length, m.max_input_tokens, m.max_context_length);
    const maxOutputTokens = positive(m.max_output_tokens, m.max_completion_tokens);
    // 'priority' puts Fast in the composer (Discord: Lifesign).
    const serviceTiers = tiersOf(m.service_tiers);
    // An image model is sent to /images/generations, not chat.
    const imageOutput = drawsImages(m);
    return {
        ...base,
        ...(reasoning ? { reasoning: true } : {}),
        ...(levels.length > 0 ? { reasoningLevels: levels } : {}),
        ...(contextWindow ? { contextWindow } : {}),
        ...(maxOutputTokens ? { maxOutputTokens } : {}),
        ...(serviceTiers.length > 0 ? { serviceTiers } : {}),
        ...(imageOutput ? { imageOutput: true } : {}),
    };
}
