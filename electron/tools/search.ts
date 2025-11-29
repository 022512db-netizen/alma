import path from 'node:path';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, spawnCommand, WORKSPACE_ROOT } from './utils';

const searchInputSchema = z.object({
    keyword: z.string().min(1),
    cwd: z.string().optional().default('.'),
    limit: z.number().int().positive().max(500).optional().default(100),
});

const searchOutputSchema = z.object({
    cwd: z.string(),
    matches: z.array(
        z.object({
            file: z.string(),
            line: z.number(),
            preview: z.string(),
        })
    ),
    engine: z.enum(['rg', 'grep']),
});

export const searchTool = tool<z.infer<typeof searchInputSchema>, z.infer<typeof searchOutputSchema>>({
    description: 'Search for literal keywords in the workspace using ripgrep when available.',
    inputSchema: zodSchema(searchInputSchema),
    outputSchema: zodSchema(searchOutputSchema),
    execute: async ({ keyword, cwd = '.', limit = 100 }) => {
        const resolvedCwd = resolveWorkspacePath(cwd);
        try {
            const { stdout } = await spawnCommand(
                'rg',
                ['--line-number', '--color', 'never', '--no-heading', '--max-count', String(limit), '--fixed-strings', keyword, '.'],
                resolvedCwd
            );
            const matches = stdout
                .split('\n')
                .filter(Boolean)
                .map(line => {
                    const [fileLine, ...rest] = line.split(':');
                    const [lineNumberStr, ...contentParts] = rest;
                    const preview = contentParts.join(':');
                    return {
                        file: fileLine ? path.relative(WORKSPACE_ROOT, path.resolve(resolvedCwd, fileLine)) : '',
                        line: lineNumberStr ? Number(lineNumberStr) : 0,
                        preview: preview.trim(),
                    };
                })
                .slice(0, limit);
            return { cwd: relativeToWorkspace(resolvedCwd), matches, engine: 'rg' };
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code !== 'ENOENT') {
                throw error;
            }
        }

        const { stdout } = await spawnCommand('grep', ['-RIn', '--max-count', String(limit), keyword, '.'], resolvedCwd);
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
