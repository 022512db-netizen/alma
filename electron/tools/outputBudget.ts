/**
 * How much command output the model is allowed to read in one tool result.
 *
 * Nothing bounded this before. The foreground shell accumulates every byte a
 * command prints and handed all of it to the model verbatim; the background
 * shell keeps a 200,000-character-per-stream buffer and BashOutput returned
 * that whole buffer. So one `cargo test`, one `npm ci`, one accidental `cat` of
 * a binary could add ~100k tokens to the context -- permanently, since tool
 * results are replayed on every subsequent turn -- and nothing capped the sum.
 *
 * In a benchmark run one task's prompt reached 842k tokens by step 27. Each
 * completion then took 25-55s, and the agent got 40 steps out of its 15-minute
 * budget instead of the ~150 the work needed. It did not fail the task; it ran
 * out of clock reading its own scrollback.
 *
 * The remedy is to clip, keeping both ends: the head carries the command's echo
 * and the first error, the tail carries the verdict; the middle of a 200k-line
 * build log is almost never what the model is reading for. And to say so --
 * output that has been clipped but reports itself complete is a false receipt,
 * and a model that cannot tell reads a truncated log as the whole story.
 */
export const MODEL_OUTPUT_BUDGET = 30_000;

/** Share of the budget spent on the beginning of the output; the rest is the tail. */
const HEAD_SHARE = 0.3;

export type ClippedOutput = {
    text: string;
    /** Characters dropped from the middle. 0 when the output fit. */
    elided: number;
};

export function clipOutputForModel(text: string, budget: number = MODEL_OUTPUT_BUDGET): ClippedOutput {
    if (text.length <= budget) return { text, elided: 0 };

    const headBudget = Math.floor(budget * HEAD_SHARE);
    const tailBudget = budget - headBudget;
    const head = text.slice(0, headBudget);
    const tail = text.slice(text.length - tailBudget);
    const elided = text.length - headBudget - tailBudget;
    const elidedLines = text.slice(headBudget, text.length - tailBudget).split('\n').length - 1;

    const marker =
        `\n\n... [${elided} characters (${elidedLines} lines) elided from the middle of this output — ` +
        `only the first ${headBudget} and last ${tailBudget} characters are shown. ` +
        `Re-run with grep/head/tail/sed, or redirect to a file and Read the part you need, if the middle matters.] ...\n\n`;

    return { text: `${head}${marker}${tail}`, elided };
}

/**
 * Prefix for a background shell whose own ring buffer overflowed. That loss
 * happens before this module ever sees the text -- the shell keeps the tail and
 * drops the head -- and clipping cannot bring it back, so it is worth naming
 * separately: the remedy is to re-run redirecting to a file, not to re-run with
 * a filter.
 */
export function bufferOverflowNotice(stream: 'stdout' | 'stderr', bufferLimit: number): string {
    return (
        `... [this command has produced more than ${bufferLimit} characters of ${stream}; ` +
        `everything before this point was dropped by the shell buffer and cannot be recovered. ` +
        `Re-run redirecting output to a file if you need the beginning.] ...\n\n`
    );
}
