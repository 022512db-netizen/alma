/**
 * A chat that picked its tools by hand (the composer's Tools list, not Auto)
 * gets those tools and nothing more. The catalog used to stay whole so
 * ToolSearch, or a by-name call (deferredToolsCalled), could still load any
 * tool — with every box cleared the model still wrote files with Write
 * (Discord report: "this tool I didn't select, it shouldn't be callable").
 *
 * What stays: the picked tools, the always-on display tools (widgets,
 * charts, AskUserQuestion), the tools of the turn's skills and, in artifact
 * mode, the artifact tools. Tools an earlier ToolSearch found do not: that
 * was how an unpicked tool stayed callable. ToolSearch goes too — there is
 * nothing left for it to find.
 */
import { ALWAYS_ACTIVE_TOOL_KEYS, expandActiveToolCompanions } from './tools/activeToolSet';

const AUTO_TOOL_SELECTION = '__auto__';
const ARTIFACT_TOOLS = ['Write', 'Edit', 'Read', 'Glob', 'Bash', 'Skill'];

/** Whether the turn's tool list was picked by hand (a list, not Auto, not absent). */
export function toolsChosen(toolKeys: readonly string[] | null | undefined): toolKeys is readonly string[] {
    return Array.isArray(toolKeys) && !toolKeys.includes(AUTO_TOOL_SELECTION);
}

/** The catalog without ToolSearch: a chosen list has nothing for it to find. */
export function dropToolSearch<T>(catalog: Record<string, T> | undefined): Record<string, T> | undefined {
    if (!catalog || !('ToolSearch' in catalog)) return catalog;
    const { ToolSearch: _ts, ...rest } = catalog;
    return rest;
}

/** The catalog and active list cut down to the turn's own tools. */
export function gateChosenTools<T>(
    catalog: Record<string, T>,
    activeTools: readonly string[],
    req: { toolKeys: readonly string[]; skillRequiredTools: readonly string[]; artifacts: boolean; extra?: readonly string[] }
): { catalog: Record<string, T>; activeTools: string[] } {
    const want = new Set<string>([...req.toolKeys, ...req.skillRequiredTools, ...ALWAYS_ACTIVE_TOOL_KEYS, ...(req.extra ?? [])]);
    if (req.artifacts) for (const t of ARTIFACT_TOOLS) want.add(t);
    want.delete('ToolSearch');
    const allow = new Set(expandActiveToolCompanions(want, new Set(Object.keys(catalog))));
    const out: Record<string, T> = {};
    for (const [name, tool] of Object.entries(catalog)) {
        if (allow.has(name)) out[name] = tool;
    }
    const active = new Set(activeTools.filter(name => name in out));
    for (const name of allow) if (name in out) active.add(name);
    return { catalog: out, activeTools: [...active] };
}
