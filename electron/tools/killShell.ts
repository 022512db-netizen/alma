import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { killShell } from './shellManager';

const killShellInputSchema = z.object({
    shell_id: z.string(),
});

const killShellOutputSchema = z.object({
    shell_id: z.string(),
    killed: z.boolean(),
    signal: z.string().nullable(),
});

export const killShellTool = tool<z.infer<typeof killShellInputSchema>, z.infer<typeof killShellOutputSchema>>({
    description: 'Terminate a running background bash shell.',
    inputSchema: zodSchema(killShellInputSchema),
    outputSchema: zodSchema(killShellOutputSchema),
    execute: async ({ shell_id }) => {
        const result = killShell(shell_id);
        return {
            shell_id,
            killed: result.killed,
            signal: result.signal ?? null,
        };
    },
});
