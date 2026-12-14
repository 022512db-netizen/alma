/**
 * Tool / effort settings an automated turn borrows from the thread's last
 * interactive turn.
 *
 * The renderer sends the thread's tool selection, enabled MCP servers, reasoning
 * effort and fast mode with every message it submits. Turns the server starts on
 * its own — a background task finishing while the thread is idle, a steering
 * follow-up, a /loop iteration, a /goal opening turn — carry none of that. Left
 * empty, such a turn ran with only the always-on tools, so its request sent a
 * different tool list than the turn before it. Tools sit at the very front of the
 * prompt-cache prefix, so the whole conversation was re-written to cache instead
 * of read from it (Discord #bug-report: Margma — "触发这个百分百掉缓存", a
 * background-task resume reading 0 and writing 204K on Magpie/Opus). It also
 * left the resumed turn without BashOutput/TaskOutput, the tools its own notice
 * tells it to call.
 */

export type InheritableTurnSettings = {
    toolKeys?: string[];
    enabledMCPServerIds?: string[];
    reasoningEffort?: 'off' | 'low' | 'medium' | 'high' | 'xhigh' | 'max' | 'ultra' | 'persistent';
    fastMode?: boolean;
};

/**
 * Server-initiated turns that have no tool selection of their own. 'recovery' is
 * the turn that resumes an interrupted task after a restart, 'personal-followup'
 * the personal agent's nudge turn (personalAgent.ts FOLLOWUP_SOURCE): without the
 * thread's tools they sent 37 tools after 57 and the cache missed (alma-releases#444).
 */
export const SETTINGS_INHERITING_SOURCES: ReadonlySet<string> = new Set([
    'background-resume',
    'steering-followup',
    'loop',
    'goal',
    'recovery',
    'personal-followup',
]);

/** The settings worth remembering from an interactive turn, or null when it carried no tool selection. */
export function captureInteractiveTurnSettings(
    opts: (InheritableTurnSettings & { source?: string; noTools?: boolean }) | undefined
): InheritableTurnSettings | null {
    if (!opts || opts.noTools || !Array.isArray(opts.toolKeys)) return null;
    if (opts.source && SETTINGS_INHERITING_SOURCES.has(opts.source)) return null;
    return {
        toolKeys: [...opts.toolKeys],
        enabledMCPServerIds: opts.enabledMCPServerIds ? [...opts.enabledMCPServerIds] : undefined,
        reasoningEffort: opts.reasoningEffort,
        fastMode: opts.fastMode,
    };
}

/**
 * Fill the gaps of an automated turn's opts from `fallback`. Only fields the
 * caller left undefined are filled, so an automated caller that does pick its own
 * tools or effort keeps them.
 */
export function inheritTurnSettings<T extends InheritableTurnSettings & { source?: string; noTools?: boolean }>(
    opts: T | undefined,
    fallback: InheritableTurnSettings | null | undefined
): (T & InheritableTurnSettings) | undefined {
    if (!opts?.source || !SETTINGS_INHERITING_SOURCES.has(opts.source) || opts.noTools || !fallback) return opts;
    return {
        ...opts,
        toolKeys: opts.toolKeys ?? fallback.toolKeys,
        enabledMCPServerIds: opts.enabledMCPServerIds ?? fallback.enabledMCPServerIds,
        reasoningEffort: opts.reasoningEffort ?? fallback.reasoningEffort,
        fastMode: opts.fastMode ?? fallback.fastMode,
    };
}
