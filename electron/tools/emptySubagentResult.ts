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

const FINAL_REPORT_NUDGE =
    'You have reached the step limit for this task. Do not call any more tools. ' +
    'Write your final answer now: what you did, what you found, and anything left unfinished.';

/**
 * The last step a subagent is allowed. A run that is still calling tools when
 * `stopWhen` cuts it off never gets to write its report — every long task
 * ended as "finished without writing a final answer". So the last step is
 * reserved for the report: tools stay defined (providers reject tool history
 * without tool definitions) but the model may not call them, and it is told
 * why.
 */
export function finalReportStep<M extends { role: string; content: unknown }>(
    stepNumber: number,
    maxSteps: number,
    messages: M[]
): { toolChoice: 'none'; messages: M[] } | null {
    if (maxSteps < 2 || stepNumber !== maxSteps - 1) return null;
    return { toolChoice: 'none', messages: [...messages, { role: 'user', content: FINAL_REPORT_NUDGE } as M] };
}

/**
 * The step budget, said to the subagent over the last fifth of a run
 * (budgets of 10 or more). Without it a run spends its steps reading and
 * editing and is cut off right before the cheap last step — checks, commit —
 * that its work needed (alma-releases#71, Discord: Sloan). null outside that
 * window and on the report step, which finalReportStep covers.
 */
export function budgetNote(stepNumber: number, maxSteps: number): string | null {
    if (maxSteps < 10 || stepNumber >= maxSteps - 1 || stepNumber < maxSteps - Math.ceil(maxSteps / 5)) return null;
    const left = maxSteps - 1 - stepNumber;
    return (
        `Step budget: this is step ${stepNumber + 1} of ${maxSteps}. ${left} more step(s) may call tools; after that you must write your final answer. ` +
        'Lock in finished work first — for code, run the checks and save (or commit, if your task asks for commits) what is done — before starting anything new.'
    );
}

/** finalReportStep, else the budget note appended for this step only. */
export function budgetStep<M extends { role: string; content: unknown }>(
    stepNumber: number,
    maxSteps: number,
    messages: M[]
): { toolChoice?: 'none'; messages: M[] } | null {
    const report = finalReportStep(stepNumber, maxSteps, messages);
    if (report) return report;
    const note = budgetNote(stepNumber, maxSteps);
    return note ? { messages: [...messages, { role: 'user', content: note } as M] } : null;
}
