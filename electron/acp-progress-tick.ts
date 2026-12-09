/**
 * Claude Code reports a long tool call's elapsed time as `tool_progress`,
 * which its ACP adapter forwards as a `tool_call_update` carrying only the
 * id and `in_progress`: no title, input, content or output. For an id the
 * chat has not seen (a background task's, a subagent's), the AI SDK ACP
 * provider then opens a new tool row named after the raw id — rows like
 * "toolu_01… heartbeat 1" that open on nothing (Discord: xiaoyumuxi).
 * Such a tick tells the chat nothing it shows, so it is dropped.
 */
export function isAcpProgressTick(update: unknown): boolean {
    if (!update || typeof update !== 'object') return false;
    const u = update as Record<string, unknown>;
    if (u.sessionUpdate !== 'tool_call_update') return false;
    if ((u.status ?? 'in_progress') !== 'in_progress') return false;
    if (typeof u.title === 'string' && u.title !== '') return false;
    if (u.rawInput != null || u.rawOutput != null) return false;
    if (Array.isArray(u.content) ? u.content.length > 0 : u.content != null) return false;
    if (Array.isArray(u.locations) && u.locations.length > 0) return false;
    // A tool response beyond the elapsed time (isAsync on a Task's launch) is news, not a tick.
    const meta = u._meta as { claudeCode?: { toolResponse?: unknown } } | undefined;
    const response = meta?.claudeCode?.toolResponse;
    if (response && typeof response === 'object' && Object.keys(response).some(k => k !== 'elapsedTimeSeconds')) return false;
    return true;
}
