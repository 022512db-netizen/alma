/**
 * The two fields traces are grouped by, made to mean one thing each.
 *
 * Reported on 0.0.964, both from real rows:
 *
 *   plugin-plugin:xai-grok-auth:xai-grok.chat   136 rows
 *   plugin:xai-grok-auth:xai-grok                 9 rows
 *
 * and turn_end_reason arriving as both `tool-calls` (openai, codex) and
 * `tool_calls` (z.ai, grok). Neither breaks a turn; both break every count,
 * because one provider silently becomes two rows in any GROUP BY.
 */

/**
 * Alma's provider id, not the SDK's.
 *
 * The subagent path recorded `model.provider` — the AI SDK's own label. For an
 * openai-compatible provider that label is `${name}.chat`, and Alma passes
 * `plugin-${providerId}` as the name, where providerId is already
 * `plugin:xai-grok-auth:xai-grok`. Hence the doubled prefix and the trailing
 * `.chat`. The chat path never had this because it records the id Alma itself
 * uses, which is the only one that means anything to a query.
 */
export function normalizeTraceProviderId(raw: string | null | undefined): string | null {
    let id = (raw ?? '').trim();
    if (!id) return null;

    // Strip the SDK's model-kind suffix: `.chat`, `.responses`, `.completion`.
    id = id.replace(/\.(chat|responses|completion|messages|embedding)$/i, '');

    // Unwrap however many `plugin-` wrappers the SDK naming added.
    while (id.startsWith('plugin-')) id = id.slice('plugin-'.length);

    return id || null;
}

/**
 * One spelling per outcome.
 *
 * Providers disagree about hyphens and case for the same finish reason, and the
 * disagreement is meaningless — `tool_calls` and `tool-calls` are the same
 * event. Hyphens win because that is what the AI SDK's own type uses and what
 * the majority of existing rows already say.
 */
export function normalizeTurnEndReason(raw: string | null | undefined): string | null {
    const reason = (raw ?? '').trim().toLowerCase();
    if (!reason) return null;

    const canonical = reason.replace(/_/g, '-');
    const aliases: Record<string, string> = {
        'function-call': 'tool-calls',
        'function-calls': 'tool-calls',
        'tool-call': 'tool-calls',
        stopped: 'stop',
        end: 'stop',
        eos: 'stop',
        'max-tokens': 'length',
        'max-output-tokens': 'length',
        'content-filter': 'content-filter',
        'content-filtered': 'content-filter',
    };
    return aliases[canonical] ?? canonical;
}
