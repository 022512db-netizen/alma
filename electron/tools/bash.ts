import { exec as execCallback } from 'node:child_process';
import { performance } from 'node:perf_hooks';
import { promisify } from 'node:util';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, truncateText, formatDuration } from './utils';

const exec = promisify(execCallback);

const bashInputSchema = z.object({
    cmd: z.string().min(1),
    cwd: z.string().optional().describe('Relative directory to run in'),
    timeoutMs: z.number().int().positive().max(300_000).optional(),
});

const bashOutputSchema = z.object({
    cwd: z.string(),
    exitCode: z.number(),
    stdout: z.string(),
    stderr: z.string(),
    durationMs: z.number(),
});

export const bashTool = tool<z.infer<typeof bashInputSchema>, z.infer<typeof bashOutputSchema>>({
    description: 'Execute shell commands inside the workspace. Use responsibly; stdout is truncated.',
    inputSchema: zodSchema(bashInputSchema),
    outputSchema: zodSchema(bashOutputSchema),
    execute: async ({ cmd, cwd = '.', timeoutMs = 120_000 }) => {
        const resolvedCwd = resolveWorkspacePath(cwd);
        const start = performance.now();
        try {
            const { stdout, stderr } = await exec(cmd, {
                cwd: resolvedCwd,
                timeout: timeoutMs,
                maxBuffer: 1024 * 1024 * 4,
                env: { ...process.env },
            });
            return {
                cwd: relativeToWorkspace(resolvedCwd),
                exitCode: 0,
                stdout: truncateText(stdout, 10_000).text,
                stderr: truncateText(stderr, 10_000).text,
                durationMs: formatDuration(start),
            };
        } catch (error) {
            const execError = error as NodeJS.ErrnoException & { stdout?: string; stderr?: string; code?: number };
            const stdout = execError.stdout ?? '';
            const stderr = execError.stderr ?? execError.message;
            return {
                cwd: relativeToWorkspace(resolvedCwd),
                exitCode: typeof execError.code === 'number' ? execError.code : 1,
                stdout: truncateText(stdout, 10_000).text,
                stderr: truncateText(stderr, 10_000).text,
                durationMs: formatDuration(start),
            };
        }
    },
});
