/**
 * A provider's enabled-model list, as stored, is a plain list of unique model IDs.
 *
 * Writers disagree on the shape: the settings UI sends ID strings, while a
 * provider set up through the API (e.g. imported by the Agent) can send model
 * objects. Stored as-is, one model could end up enabled twice — once as an
 * object, once as its ID after the user toggled it in settings — and the model
 * picker showed two identical, both-checked entries (Discord #bug-report:
 * Margma). Every write goes through this, and the startup migration uses it to
 * clean lists already saved mixed.
 */
export function normalizeEnabledModelIds(models: unknown): string[] {
    if (!Array.isArray(models)) return [];
    const seen = new Set<string>();
    for (const m of models) {
        const id = typeof m === 'string' ? m : m && typeof m === 'object' && 'id' in m ? String((m as { id: unknown }).id ?? '') : '';
        if (id) seen.add(id);
    }
    return [...seen];
}
