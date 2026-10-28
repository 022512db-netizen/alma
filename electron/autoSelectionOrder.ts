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
