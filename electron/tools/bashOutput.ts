import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { getShellSnapshot, listBackgroundShells } from './shellManager';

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

export const bashOutputTool = tool<z.infer<typeof bashOutputInputSchema>, z.infer<typeof bashOutputSchema>>({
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
        return {
            bash_id,
            stdout: applyFilter(snapshot.stdout, filter),
            stderr: applyFilter(snapshot.stderr, filter),
            stdoutTruncated: snapshot.stdoutTruncated,
            stderrTruncated: snapshot.stderrTruncated,
            running: snapshot.running,
            exitCode: typeof snapshot.exitCode === 'number' ? snapshot.exitCode : null,
            signal: snapshot.signal ?? null,
            startedAt: snapshot.startedAt,
            finishedAt: snapshot.finishedAt ?? null,
            timedOut: snapshot.timedOut,
        };
    },
});
