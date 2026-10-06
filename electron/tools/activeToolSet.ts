/**
 * Single source of truth for the "active" tool set — the small list handed to the
 * AI SDK as `activeTools`, which limits what actually goes on the WIRE each turn.
 *
 * Architecture: the full tool catalog is always loaded into `selectedTools` (so
 * ToolSearch can dynamically activate ANY tool mid-turn — the AI SDK has no way to
 * add tools to the catalog after streamText starts). `activeTools` is the filter that
 * keeps the wire small. Two hard invariants, both of which have been violated before:
 *
 *   - It must NEVER be the full catalog (PM-011: a missing filter shipped all ~145
 *     tools, wasting tokens on every provider and tripping Anthropic's tool-count
 *     check on claude-subscription).
 *   - The always-on tools must NEVER silently drop (PM-126: a second rebuild site
 *     dropped the generative-UI tools).
 *
 * Centralising the build here is the structural fix: the rebuild sites can no longer
 * drift apart, and the logic is unit-tested.
 */

/** Tools always exposed regardless of per-turn selection. ToolSearch is mandatory —
 * it's how the model reaches everything NOT in the initial active set. */
export const ALWAYS_ACTIVE_TOOL_KEYS = ['ToolSearch', 'AskUserQuestion', 'widgetReadme', 'widgetRenderer', 'pieChart', 'barChart'] as const;

/** PTC orchestration + direct delegation tools, added only when present in the catalog. */
export const PTC_ACTIVE_TOOL_KEYS = ['run_script', 'Task', 'TaskOutput'] as const;

/** A parent tool must never be exposed without the tools needed to finish or
 * cancel the work it starts. This applies to initial selection and tools
 * activated later through ToolSearch. */
const TOOL_COMPANIONS: Readonly<Record<string, readonly string[]>> = {
    Bash: ['BashOutput', 'KillShell'],
    Task: ['TaskOutput'],
};

export function expandActiveToolCompanions(activeToolKeys: Iterable<string>, availableToolKeys: ReadonlySet<string>): string[] {
    const expanded = new Set(activeToolKeys);
    for (const [parent, companions] of Object.entries(TOOL_COMPANIONS)) {
        if (!expanded.has(parent)) continue;
        for (const companion of companions) {
            if (availableToolKeys.has(companion)) expanded.add(companion);
        }
    }
    return Array.from(expanded);
}

/**
 * Build the initial `activeTools` list. Always returns a small, non-empty set
 * (the always-on tools at minimum) — never undefined, never the full catalog.
 *
 * @param effectiveToolKeys tools selected for this turn (may be empty — that's fine)
 * @param availableToolKeys keys present in the full catalog (`selectedTools`); used to
 *   avoid activating tools that don't exist
 * @param ptcEnabled whether programmatic tool calling is on (gates run_script + delegation)
 */
export function buildInitialActiveTools(effectiveToolKeys: readonly string[], availableToolKeys: ReadonlySet<string>, ptcEnabled: boolean): string[] {
    const set = new Set<string>(effectiveToolKeys);
    for (const t of ALWAYS_ACTIVE_TOOL_KEYS) set.add(t);
    // PTC: keep run_script directly callable, plus delegation (Task/TaskOutput) — run_script
    // intentionally rejects Task, so the model must be able to call it directly.
    if (ptcEnabled && availableToolKeys.has('run_script')) {
        for (const t of PTC_ACTIVE_TOOL_KEYS) {
            if (availableToolKeys.has(t)) set.add(t);
        }
    }
    return expandActiveToolCompanions(set, availableToolKeys);
}

/**
 * Whether the model can see a pointer to an overflow archive in its context. Alma's own
 * compaction marker tells it to open that archive with Read, so Read must then be
 * callable even when this turn's selection left it out — otherwise the call fails with
 * NoSuchToolError (Discord report: "Model tried to call unavailable tool 'Read'").
 */
export function mentionsOverflowArchive(messages: readonly { role: string; content: unknown }[], overflowDir: string): boolean {
    // Tool outputs are often JSON, where a Windows path appears with escaped backslashes.
    const escapedDir = JSON.stringify(overflowDir).slice(1, -1);
    for (const message of messages) {
        if (message.role !== 'tool' || !Array.isArray(message.content)) continue;
        for (const part of message.content as { output?: unknown }[]) {
            const output = part?.output;
            if (output === undefined) continue;
            const text = typeof output === 'string' ? output : JSON.stringify(output);
            if (text.includes(overflowDir) || text.includes(escapedDir)) return true;
        }
    }
    return false;
}
