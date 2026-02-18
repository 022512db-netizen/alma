import type { Stats } from 'node:fs';
import fs from 'node:fs/promises';
import path from 'node:path';
import fg from 'fast-glob';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, coercedBoolean } from './utils';

type EntryType = 'file' | 'directory' | 'symlink' | 'other';

const globInputSchema = z.object({
    pattern: z.string().min(1),
    path: z.string().optional().default('.'),
    limit: z.number().int().positive().max(2000).optional().default(200),
    includeStats: coercedBoolean().optional().default(true),
});

const globOutputSchema = z.object({
    cwd: z.string(),
    pattern: z.string(),
    matches: z.array(
        z.object({
            path: z.string(),
            type: z.enum(['file', 'directory', 'symlink', 'other']),
            size: z.number().optional(),
            modifiedAt: z.string().optional(),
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
    description: 'Find files by glob pattern relative to a workspace directory.',
    inputSchema: zodSchema(globInputSchema),
    outputSchema: zodSchema(globOutputSchema),
    execute: async ({ pattern, path: cwd = '.', limit = 200, includeStats = true }) => {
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
                    size: includeStats && !stat.isDirectory() ? stat.size : undefined,
                    modifiedAt: includeStats ? stat.mtime.toISOString() : undefined,
                };
            })
        );

        return {
            cwd: relativeToWorkspace(resolvedCwd),
            pattern,
            matches: detailed,
        };
    },
});
