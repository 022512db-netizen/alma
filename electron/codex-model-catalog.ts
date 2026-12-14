import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { acpAlmaEffortLevels, acpEffortCapabilities, sameAcpEffortLevels } from './acp-session-model';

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

/**
 * What the catalog says of each model: which have a fast speed tier, and the
 * thinking-depth values each takes (`supported_reasoning_levels`). codex-acp
 * shows its thinking-depth option for the session's current model only, so
 * any other model had no Reasoning picker until it had run a turn (X: @wzseng).
 */
export interface CodexCatalog {
    fast: Set<string>;
    effort: Map<string, string[]>;
}

/** The catalog, empty when there is no readable one. */
export function readCodexCatalog(file: string = codexCatalogPath()): CodexCatalog {
    const out: CodexCatalog = { fast: new Set(), effort: new Map() };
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
        const o = m as { slug?: unknown; additional_speed_tiers?: unknown; service_tiers?: unknown; supported_reasoning_levels?: unknown };
        if (typeof o.slug !== 'string' || !o.slug) continue;
        const speed = Array.isArray(o.additional_speed_tiers) && o.additional_speed_tiers.includes('fast');
        const tiers =
            Array.isArray(o.service_tiers) &&
            o.service_tiers.some(t => t && typeof t === 'object' && (t as { id?: unknown }).id === 'priority');
        if (speed || tiers) out.fast.add(o.slug);
        if (Array.isArray(o.supported_reasoning_levels)) {
            const values = o.supported_reasoning_levels
                .map(l => (typeof l === 'string' ? l : l && typeof l === 'object' ? (l as { effort?: unknown }).effort : undefined))
                .filter((v): v is string => typeof v === 'string' && v.length > 0);
            if (values.length > 0) out.effort.set(o.slug, values);
        }
    }
    return out;
}

/** The slugs the catalog gives a fast speed tier; empty when there is no readable catalog. */
export function codexFastModelIds(file: string = codexCatalogPath()): Set<string> {
    return readCodexCatalog(file).fast;
}

/** Whether an ACP provider row runs Codex's adapter (the built-in preset or a command naming it). */
export function isCodexAcpCommand(acpCommand: string | null | undefined, acpArgs?: readonly string[] | null): boolean {
    if (!acpCommand) return false;
    if (acpCommand === 'codex-acp') return true;
    return [acpCommand, ...(acpArgs ?? [])].some(a => typeof a === 'string' && /codex-acp/i.test(a));
}

type StoredModel = { id?: unknown; capabilities?: Record<string, unknown> | null };

/**
 * Mark Fast and the thinking-depth levels the catalog gives a model, where
 * nothing is known yet: a model that has run a turn carries acpEffortLevels,
 * and what the live session showed then stays the truth. Returns null when
 * nothing changed.
 */
export function withCodexCatalog<T extends StoredModel>(models: readonly T[], catalog: CodexCatalog): T[] | null {
    if (catalog.fast.size === 0 && catalog.effort.size === 0) return null;
    let changed = false;
    const next = models.map(m => {
        if (!m || typeof m.id !== 'string') return m;
        const caps = m.capabilities ?? {};
        if (caps.acpEffortLevels) {
            // Re-derive reasoningLevels when an already-recorded raw list holds a newly supported level (e.g. persistent).
            if (catalog.effort.size > 0 && Array.isArray(caps.acpEffortLevels) && Array.isArray(caps.reasoningLevels)) {
                const rawLevels = caps.acpEffortLevels.filter((v): v is string => typeof v === 'string');
                const recomputed = acpAlmaEffortLevels(rawLevels);
                if (recomputed.length > 0 && !sameAcpEffortLevels(caps.reasoningLevels as readonly string[], recomputed)) {
                    changed = true;
                    return { ...m, capabilities: { ...caps, reasoning: true, reasoningLevels: recomputed } };
                }
            }
            return m;
        }
        const add: Record<string, unknown> = {};
        if (catalog.fast.has(m.id) && !caps.acpFastMode) add.acpFastMode = true;
        const values = catalog.effort.get(m.id);
        if (values) Object.assign(add, acpEffortCapabilities(values));
        if (Object.keys(add).length === 0) return m;
        changed = true;
        return { ...m, capabilities: { ...caps, ...add } };
    });
    return changed ? next : null;
}

/** Fast only (see withCodexCatalog). */
export function withCodexCatalogFast<T extends StoredModel>(models: readonly T[], fastIds: ReadonlySet<string>): T[] | null {
    return withCodexCatalog(models, { fast: new Set(fastIds), effort: new Map() });
}
