/**
 * Which step's usage anchors a prepareStep compaction check, or `skip` when
 * the step is not checked at all.
 *
 * Step N > 0 is anchored on the call's previous step (its usage prices the
 * request it sent; only its tool results are new). Step 0 of the turn's first
 * streamText call was already checked before the call (the turn-start
 * decision). Step 0 of a continuation call — auto-continue, steering fold-in,
 * the AttemptCompletion retry — was not: it re-sends the previous call's last
 * step plus that step's output and tool results, which no check has priced.
 * Skipping it let a long tool loop send a 353k request to a 272k window. It is
 * anchored on the previous call's last step, exactly as step N is on step N-1.
 *
 * Go mirrors this in turns/compaction.go (due / step).
 */
export function stepCompactionAnchor<S>(stepNumber: number, streamCallIndex: number, steps: readonly S[], previousCallLastStep: S | undefined): S | 'skip' {
    if (stepNumber > 0) return steps[steps.length - 1] ?? 'skip';
    if (streamCallIndex > 0 && previousCallLastStep) return previousCallLastStep;
    return 'skip';
}
