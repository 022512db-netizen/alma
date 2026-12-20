/**
 * A read-only turn: a side question (旁聊, /side, /btw) asked beside the main
 * thread. It answers from the conversation and may read to do it, but runs
 * nothing and changes nothing — no shell, no edits, no subagents, no MCP
 * tools, no skill's tools (Discord: xiaoyumuxi).
 *
 * The turn keeps a tools list (only the reading ones) instead of none: the
 * branched history carries the main thread's tool calls, and a request with
 * tool_use blocks but no tools is refused by Anthropic.
 */

/** The tools a read-only turn asks for. */
export const READ_ONLY_TOOL_KEYS = ['Read', 'Grep', 'Glob'] as const;

/** All a read-only turn may hold: reading, and the in-chat charts and widgets it answers with. */
const READ_ONLY_ALLOWED = new Set<string>([...READ_ONLY_TOOL_KEYS, 'widgetReadme', 'widgetRenderer', 'pieChart', 'barChart']);

export const READ_ONLY_TURN_PROMPT =
    '\n\n# Side question\nThis is a side question asked beside the main conversation, not a task. Answer it from the conversation so far; you may read files to answer. Do not run commands, change files, or start any work — if the question asks for that, say it belongs in the main conversation.';

/** The turn's tools after every other gate: only reading, for a read-only turn. Unchanged otherwise. */
export function readOnlyToolGate<T>(
    readOnly: boolean | undefined,
    tools: Record<string, T> | undefined,
    keys: { effectiveToolKeys: string[]; initialActiveTools?: string[] }
): { tools: Record<string, T> | undefined; effectiveToolKeys: string[]; initialActiveTools?: string[] } {
    if (!readOnly || !tools) return { tools, ...keys };
    const kept = Object.fromEntries(Object.entries(tools).filter(([name]) => READ_ONLY_ALLOWED.has(name)));
    return {
        tools: kept,
        effectiveToolKeys: keys.effectiveToolKeys.filter(n => n in kept),
        ...(keys.initialActiveTools ? { initialActiveTools: keys.initialActiveTools.filter(n => n in kept) } : {}),
    };
}
