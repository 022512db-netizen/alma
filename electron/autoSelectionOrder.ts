/**
 * Merge a thread's earlier auto-selected skills (or tools) with this turn's picks
 * in an order that only ever grows at the end.
 *
 * The selected skills are listed in the system prompt (<available_skills>) in
 * this order. The merge used to put this turn's picks first and the thread's
 * earlier picks after them, so any turn that picked a different subset —
 * typically a background-task notice, which picks nothing — reordered the list,
 * changed the system prompt, and the whole conversation was written to the
 * prompt cache again instead of read from it (Discord #bug-report: Margma —
 * "依旧是百分百掉缓存", Claude via Magpie). Earlier picks now keep their place,
 * new ones are appended, and a turn whose analysis failed keeps the earlier
 * picks instead of dropping them.
 */
export function mergeAutoSelection(earlier: Iterable<string>, current: Iterable<string> | null | undefined): string[] {
    const merged = new Set<string>(earlier);
    for (const id of current ?? []) merged.add(id);
    return [...merged];
}

/**
 * Whether a turn may add new auto-selected tools and skills, or must reuse the
 * thread's earlier picks as they are.
 *
 * A background-task notice is server text, not a new request: it names
 * BashOutput and TaskOutput, so the tool analysis reliably picked whichever of
 * them the thread did not have yet. That added a tool, tools sit at the very
 * front of the prompt-cache prefix, and the resumed turn wrote the whole
 * conversation to cache again (Discord #bug-report: Margma — "依旧百分百复现",
 * a full miss on every background-task resume, Claude via Magpie). The tools
 * that finish the work are already there: Bash brings BashOutput and Task
 * brings TaskOutput (see activeToolSet.ts), and ToolSearch reaches the rest.
 */
export function picksNewAutoSelection(source: string | undefined): boolean {
    return source !== 'background-resume';
}
