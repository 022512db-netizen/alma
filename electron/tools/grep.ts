import path from 'node:path';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, spawnCommand, WORKSPACE_ROOT } from './utils';

const grepInputSchema = z.object({
    keyword: z.string().min(1),
    cwd: z.string().optional().default('.'),
    limit: z.number().int().positive().max(500).optional().default(100),
});

const grepOutputSchema = z.object({
    cwd: z.string(),
    matches: z.array(
        z.object({
            file: z.string(),
            line: z.number(),
            preview: z.string(),
        })
    ),
    engine: z.literal('grep'),
});

export const grepTool = tool<z.infer<typeof grepInputSchema>, z.infer<typeof grepOutputSchema>>({
    description: 'Search for literal keywords in the workspace using grep.',
    inputSchema: zodSchema(grepInputSchema),
    outputSchema: zodSchema(grepOutputSchema),
    execute: async ({ keyword, cwd = '.', limit = 100 }) => {
        const resolvedCwd = resolveWorkspacePath(cwd);
        let stdout: string;
        try {
            ({ stdout } = await spawnCommand('grep', ['-RIn', '--color', 'never', '--max-count', String(limit), '--fixed-strings', keyword, '.'], resolvedCwd));
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
                throw new Error('grep command not found in PATH. Please install grep to use the grep tool.');
            }
            throw error;
        }
        const matches = stdout
            .split('\n')
            .filter(Boolean)
            .map(line => {
                const [file, lineNumberStr, ...contentParts] = line.split(':');
                return {
                    file: file ? path.relative(WORKSPACE_ROOT, path.resolve(resolvedCwd, file)) : '',
                    line: lineNumberStr ? Number(lineNumberStr) : 0,
                    preview: contentParts.join(':').trim(),
                };
            })
            .slice(0, limit);
        return { cwd: relativeToWorkspace(resolvedCwd), matches, engine: 'grep' };
    },
});
