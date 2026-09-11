import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { getShellSnapshot, listBackgroundShells, markShellOutputRead } from './shellManager';
import { notifyBackgroundTaskConsumed } from '../services/backgroundTaskResume';
import { OUTPUT_LIMIT } from './shellManager';
import { bufferOverflowNotice, clipOutputForModel } from './outputBudget';

const bashOutputInputSchema = z.object({
    bash_id: z.string(),
    filter: z.string().optional(),
});

const bashOutputSchema = z.object({
    bash_id: z.string(),
    stdout: z.string(),
    stderr: z.string(),
    stdoutTruncated: z.boolean(),
    stderrTruncated: z.boolean(),
    running: z.boolean(),
    exitCode: z.number().nullable(),
    signal: z.string().nullable(),
    startedAt: z.string(),
    finishedAt: z.string().nullable(),
    timedOut: z.boolean(),
});

const applyFilter = (text: string, filter?: string): string => {
    if (!filter) return text;
    let regex: RegExp;
    try {
        regex = new RegExp(filter, 'i');
    } catch (error) {
        throw new Error(`Invalid filter expression: ${(error as Error).message}`);
    }
    return text
        .split('\n')
        .filter(line => regex.test(line))
        .join('\n');
};

/**
 * Everything the model is about to read from one stream: the shell's buffer may
 * already have dropped the head, the filter narrows it, and what survives still
 * has to fit one tool result's budget. Each loss is reported where it happened.
 */
const prepareStream = (raw: string, overflowed: boolean, stream: 'stdout' | 'stderr', filter?: string): { text: string; complete: boolean } => {
    const filtered = applyFilter(raw, filter);
    const clipped = clipOutputForModel(filtered);
    const prefix = overflowed ? bufferOverflowNotice(stream, OUTPUT_LIMIT) : '';
    return { text: prefix + clipped.text, complete: !overflowed && clipped.elided === 0 };
};

export const bashOutputTool = tool({
    description: 'Retrieve stdout/stderr from a running or completed background bash command.',
    inputSchema: zodSchema(bashOutputInputSchema),
    outputSchema: zodSchema(bashOutputSchema),
    execute: async ({ bash_id, filter }) => {
        const snapshot = getShellSnapshot(bash_id);
        if (!snapshot) {
            // Give a helpful hint for long-running commands that were auto-backgrounded
            const shells = listBackgroundShells();
            const hint = shells
                .slice(-10)
                .map(s => `${s.id} ${s.command}`)
                .join('\n');
            throw new Error(`Background shell ${bash_id} not found. Recent shells:\n${hint}`);
        }
        // Record the read watermark: if the shell later exits successfully without
        // printing anything further, its completion carries no news and the resume
        // bridge suppresses the redundant "task finished" wake-up.
        markShellOutputRead(bash_id);
        // Shell has finished: the model has seen its final output in-turn, so tell the
        // resume bridge not to wake the thread again for a completion already surfaced.
        if (!snapshot.running) {
            notifyBackgroundTaskConsumed(bash_id);
        }
        const stdout = prepareStream(snapshot.stdout, snapshot.stdoutTruncated, 'stdout', filter);
        const stderr = prepareStream(snapshot.stderr, snapshot.stderrTruncated, 'stderr', filter);
        return {
            bash_id,
            stdout: stdout.text,
            stderr: stderr.text,
            // True whenever what the model just read is not the whole stream --
            // whether the shell buffer dropped the head or the budget clipped
            // the middle. Both mean "do not treat this as the complete log".
            stdoutTruncated: !stdout.complete,
            stderrTruncated: !stderr.complete,
            running: snapshot.running,
            exitCode: typeof snapshot.exitCode === 'number' ? snapshot.exitCode : null,
            signal: snapshot.signal ?? null,
            startedAt: snapshot.startedAt,
            finishedAt: snapshot.finishedAt ?? null,
            timedOut: snapshot.timedOut,
        };
    },
});
