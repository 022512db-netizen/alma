import type { Stats } from 'node:fs';
import fs from 'node:fs/promises';
import path from 'node:path';
import fg from 'fast-glob';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace } from './utils';

type EntryType = 'file' | 'directory' | 'symlink' | 'other';

const globInputSchema = z.object({
    pattern: z.string().optional().default('**/*'),
    cwd: z.string().optional().default('.'),
    limit: z.number().int().positive().max(1000).optional().default(200),
});

const globOutputSchema = z.object({
    cwd: z.string(),
    matches: z.array(
        z.object({
            path: z.string(),
            type: z.enum(['file', 'directory', 'symlink', 'other']),
            size: z.number().optional(),
            modifiedAt: z.string(),
        })
    ),
});

const getEntryType = (stat: Stats): EntryType => {
    if (stat.isDirectory()) return 'directory';
    if (stat.isFile()) return 'file';
    if (stat.isSymbolicLink()) return 'symlink';
    return 'other';
};

export const globTool = tool<z.infer<typeof globInputSchema>, z.infer<typeof globOutputSchema>>({
    description: 'Match files and directories using glob patterns relative to the workspace root.',
    inputSchema: zodSchema(globInputSchema),
    outputSchema: zodSchema(globOutputSchema),
    execute: async ({ pattern = '**/*', cwd = '.', limit = 200 }) => {
        const resolvedCwd = resolveWorkspacePath(cwd);
        const matches = await fg(pattern, {
            cwd: resolvedCwd,
            dot: true,
            onlyFiles: false,
            followSymbolicLinks: false,
            unique: true,
            suppressErrors: true,
        });

        const limited = matches.slice(0, limit);
        const detailed = await Promise.all(
            limited.map(async match => {
                const absolutePath = path.resolve(resolvedCwd, match);
                const stat = await fs.lstat(absolutePath);
                return {
                    path: relativeToWorkspace(absolutePath),
                    type: getEntryType(stat),
                    size: stat.isDirectory() ? undefined : stat.size,
                    modifiedAt: stat.mtime.toISOString(),
                };
            })
        );

        return {
            cwd: relativeToWorkspace(resolvedCwd),
            matches: detailed,
        };
    },
});
