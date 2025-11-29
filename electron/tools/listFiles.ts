import fs from 'node:fs/promises';
import path from 'node:path';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace } from './utils';

type EntryType = 'file' | 'directory' | 'symlink' | 'other';

const listFilesInputSchema = z.object({
    path: z.string().default('.').optional(),
    limit: z.number().int().positive().max(500).optional().default(100),
});

const listFilesOutputSchema = z.object({
    path: z.string(),
    entries: z.array(
        z.object({
            name: z.string(),
            type: z.enum(['file', 'directory', 'symlink', 'other']),
            size: z.number().optional(),
            modifiedAt: z.string(),
        })
    ),
});

export const listFilesTool = tool<z.infer<typeof listFilesInputSchema>, z.infer<typeof listFilesOutputSchema>>({
    description: 'List directory entries relative to the workspace root.',
    inputSchema: zodSchema(listFilesInputSchema),
    outputSchema: zodSchema(listFilesOutputSchema),
    execute: async ({ path: targetPath = '.', limit = 100 }) => {
        const resolved = resolveWorkspacePath(targetPath);
        let entries;
        try {
            entries = await fs.readdir(resolved, { withFileTypes: true });
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code === 'ENOTDIR') {
                const stat = await fs.stat(resolved);
                let entryType: EntryType = 'other';
                if (stat.isDirectory()) {
                    entryType = 'directory';
                } else if (stat.isSymbolicLink()) {
                    entryType = 'symlink';
                } else if (stat.isFile()) {
                    entryType = 'file';
                }
                return {
                    path: relativeToWorkspace(resolved),
                    entries: [
                        {
                            name: path.basename(resolved),
                            type: entryType,
                            size: stat.size,
                            modifiedAt: stat.mtime.toISOString(),
                        },
                    ],
                };
            }
            throw error;
        }

        const detailed = await Promise.all(
            entries.slice(0, limit).map(async entry => {
                const entryPath = path.join(resolved, entry.name);
                const stat = await fs.stat(entryPath);
                let entryType: EntryType = 'other';
                if (entry.isDirectory()) {
                    entryType = 'directory';
                } else if (entry.isFile()) {
                    entryType = 'file';
                } else if (entry.isSymbolicLink()) {
                    entryType = 'symlink';
                }
                return {
                    name: entry.name,
                    type: entryType,
                    size: stat.isDirectory() ? undefined : stat.size,
                    modifiedAt: stat.mtime.toISOString(),
                };
            })
        );

        return {
            path: relativeToWorkspace(resolved),
            entries: detailed,
        };
    },
});
