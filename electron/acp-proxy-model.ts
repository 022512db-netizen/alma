/**
 * Which model Alma's local Anthropic proxy (/anthropic-proxy/:providerId) sends upstream
 * for a Claude Code ACP session linked to an OpenAI-compatible or plugin provider.
 *
 * Claude Code picks the model of every request itself: the main loop runs the model the
 * session is switched to (ACP config option "model": haiku / opus / default …), each alias
 * resolved through the ANTHROPIC_DEFAULT_*_MODEL / ANTHROPIC_MODEL env Alma launches it
 * with, and background calls (titles, summaries) use the small/fast (haiku) slot. The
 * proxy used to replace every request's model with the session's single target model
 * (the mapping's default model), so switching the picker to "haiku" changed what Claude
 * Code asked for but the gateway still received the default model on every request.
 *
 * The forced target exists for models the linked provider cannot serve, i.e. Claude
 * Code's own Anthropic ids ("claude-sonnet-4-…") when no mapping covers a slot. A request
 * for a model the linked provider does serve, or one the session's model mapping names,
 * is Claude Code's real choice and goes through unchanged.
 */

/** The ACP provider's Claude Code model mapping (provider.acpModelMapping). */
export interface AcpModelMappingLike {
    defaultModel?: string;
    opusModel?: string;
    sonnetModel?: string;
    haikuModel?: string;
    subagentModel?: string;
}

/**
 * The model ids the user mapped Claude Code's slots to. Only explicit mapping entries
 * count: the launch env falls back to Alma's selected id (e.g. the alias "haiku") for an
 * unmapped slot, and such a fallback is not a model the linked provider serves.
 */
export function acpMappedModelIds(mapping: AcpModelMappingLike | null | undefined): string[] {
    if (!mapping) return [];
    const ids = new Set<string>();
    for (const value of [mapping.defaultModel, mapping.opusModel, mapping.sonnetModel, mapping.haikuModel, mapping.subagentModel]) {
        const id = typeof value === 'string' ? value.trim() : '';
        if (id) ids.add(id);
    }
    return [...ids];
}

/** Strip a context-window suffix Claude Code may carry on an id ("model[1m]"). */
function baseModelId(model: string): string {
    return model.replace(/\[[^\]]*\]$/, '');
}

/**
 * The model to send upstream: the request's own model when the linked provider knows it
 * (`knownModels`: the session's mapped models plus the provider's model ids), otherwise
 * the session's forced target, otherwise the request's model untouched.
 */
export function resolveAcpProxyModel(
    requestModel: unknown,
    sessionTarget: string | undefined,
    knownModels: Iterable<string | undefined | null>
): string | undefined {
    const requested = typeof requestModel === 'string' && requestModel.trim() ? requestModel.trim() : undefined;
    if (requested) {
        const known = new Set<string>();
        for (const m of knownModels) {
            if (typeof m === 'string' && m.trim()) known.add(m.trim());
        }
        if (known.has(requested)) return requested;
        const base = baseModelId(requested);
        if (known.has(base)) return base;
    }
    return sessionTarget || requested;
}
