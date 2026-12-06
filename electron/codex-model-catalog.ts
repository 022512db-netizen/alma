import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

/**
 * Codex's own model catalog, `$CODEX_HOME/models_cache.json`, which the Codex
 * app-server inside codex-acp keeps fresh. codex-acp shows its Fast switch
 * ("fast-mode") only for the session's current model, so a model the user has
 * not run yet had no recorded Fast and /fast refused it (Discord: Sloan). The
 * catalog lists every model's speed tiers up front.
 */
export function codexCatalogPath(env: { CODEX_HOME?: string } = process.env): string {
    const home = env.CODEX_HOME?.trim();
    return path.join(home || path.join(os.homedir(), '.codex'), 'models_cache.json');
}

/** The slugs the catalog gives a fast speed tier; empty when there is no readable catalog. */
export function codexFastModelIds(file: string = codexCatalogPath()): Set<string> {
    const out = new Set<string>();
    let data: unknown;
    try {
        data = JSON.parse(fs.readFileSync(file, 'utf8'));
    } catch {
        return out;
    }
    const models = (data as { models?: unknown })?.models;
    if (!Array.isArray(models)) return out;
    for (const m of models) {
        if (!m || typeof m !== 'object') continue;
        const o = m as { slug?: unknown; additional_speed_tiers?: unknown; service_tiers?: unknown };
        if (typeof o.slug !== 'string' || !o.slug) continue;
        const speed = Array.isArray(o.additional_speed_tiers) && o.additional_speed_tiers.includes('fast');
        const tiers =
            Array.isArray(o.service_tiers) &&
            o.service_tiers.some(t => t && typeof t === 'object' && (t as { id?: unknown }).id === 'priority');
        if (speed || tiers) out.add(o.slug);
    }
    return out;
}

/** Whether an ACP provider row runs Codex's adapter (the built-in preset or a command naming it). */
export function isCodexAcpCommand(acpCommand: string | null | undefined, acpArgs?: readonly string[] | null): boolean {
    if (!acpCommand) return false;
    if (acpCommand === 'codex-acp') return true;
    return [acpCommand, ...(acpArgs ?? [])].some(a => typeof a === 'string' && /codex-acp/i.test(a));
}

type StoredModel = { id?: unknown; capabilities?: Record<string, unknown> | null };

/**
 * Mark acpFastMode on the models the catalog gives Fast, where nothing is
 * known yet: a model that has run a turn carries acpEffortLevels, and what the
 * live session showed then stays the truth. Returns null when nothing changed.
 */
export function withCodexCatalogFast<T extends StoredModel>(models: readonly T[], fastIds: ReadonlySet<string>): T[] | null {
    if (fastIds.size === 0) return null;
    let changed = false;
    const next = models.map(m => {
        if (!m || typeof m.id !== 'string' || !fastIds.has(m.id)) return m;
        const caps = m.capabilities ?? {};
        if (caps.acpFastMode || caps.acpEffortLevels) return m;
        changed = true;
        return { ...m, capabilities: { ...caps, acpFastMode: true } };
    });
    return changed ? next : null;
}
