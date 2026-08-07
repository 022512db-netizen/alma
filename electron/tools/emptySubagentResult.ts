/**
 * What to hand back when a subagent finishes without writing a final answer.
 *
 * "Task completed successfully." was worse than nothing: the parent agent is
 * told the work is done and given no way to tell a real result from an empty
 * one, which is the "subagent completed but returned no information" report.
 * A subagent that produced no prose still DID things — say what, and say why
 * there is no summary, so the caller can decide whether to re-run it or read
 * the artifacts itself.
 */
export function describeEmptySubagentResult(opts: { toolNames: string[]; finishReason?: string; steps: number }): string {
    const parts: string[] = ['The subagent finished without writing a final answer.'];
    if (opts.toolNames.length > 0) {
        const counted = new Map<string, number>();
        for (const n of opts.toolNames) counted.set(n, (counted.get(n) ?? 0) + 1);
        const summary = [...counted.entries()].map(([n, c]) => (c > 1 ? `${n}×${c}` : n)).join(', ');
        parts.push(`It ran ${opts.toolNames.length} tool call(s) over ${opts.steps} step(s): ${summary}.`);
    } else {
        parts.push(`It ran no tools over ${opts.steps} step(s).`);
    }
    if (opts.finishReason) {
        parts.push(`Finish reason: ${opts.finishReason}.`);
        if (opts.finishReason === 'length') {
            parts.push('That means it hit the output limit mid-thought — re-run with a narrower task.');
        }
    }
    parts.push('Treat this as an INCOMPLETE result: inspect what it changed, or re-run with a more specific instruction.');
    return parts.join(' ');
}
