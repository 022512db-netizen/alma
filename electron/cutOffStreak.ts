/**
 * A tool call cut off in transit is issued again (AutoContinue), but a
 * provider that cuts a long call once tends to cut the same call again: a
 * Gemini relay dropped an 8–12 KB Bash call every time, and the turn re-wrote
 * it ten times over before giving up (X: @Xezn_w). After this many cuts in a
 * row the turn stops and says why, instead of retrying the same thing.
 * Mirrored by server-go/internal/turns (maxCutOffContinues, cutOffStopMessage).
 */
export const MAX_CUT_OFF_CONTINUES = 2;

/** The error a turn ends with when its tool call was cut off `times` times in a row. */
export function cutOffStopMessage(tool: string, times: number): string {
    return `The ${tool} call was cut off ${times} times in a row while the model was still writing its arguments: the provider ended the reply mid-call each time, so Alma stopped retrying. Ask for the work in smaller steps (a long script as a file written in parts), or try another model or provider.`;
}

/** Counts cut-off tool calls in a row; any other ending resets it. */
export class CutOffStreak {
    private n = 0;
    /** Records one ending; true when the turn should stop rather than continue. */
    exceeded(cutOffTool: string | null | undefined): boolean {
        if (!cutOffTool) {
            this.n = 0;
            return false;
        }
        this.n++;
        return this.n > MAX_CUT_OFF_CONTINUES;
    }
    get count(): number {
        return this.n;
    }
}
