import fs from 'node:fs/promises';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, assertFileExists, DEFAULT_MAX_BYTES } from './utils';

const readInputSchema = z.object({
    file_path: z.string(),
    offset: z.number().int().nonnegative().optional().default(0),
    limit: z.number().int().positive().max(10000).optional().default(500),
    max_bytes: z.number().int().positive().max(1_000_000).optional().default(DEFAULT_MAX_BYTES),
});

const readOutputSchema = z.object({
    file_path: z.string(),
    offset: z.number(),
    limit: z.number(),
    total_lines: z.number(),
    truncated: z.boolean(),
    content: z.string(),
});

export const readTool = tool<z.infer<typeof readInputSchema>, z.infer<typeof readOutputSchema>>({
    description: 'Read text from a workspace file with optional offset/limit controls. Limit must be <= 10000 lines.',
    inputSchema: zodSchema(readInputSchema),
    outputSchema: zodSchema(readOutputSchema),
    execute: async ({ file_path, offset = 0, limit = 500, max_bytes }) => {
        const resolved = resolveWorkspacePath(file_path);
        await assertFileExists(resolved);
        const buffer = await fs.readFile(resolved);
        const truncated = buffer.byteLength > max_bytes;
        const text = (truncated ? buffer.subarray(0, max_bytes) : buffer).toString('utf8');
        const lines = text.split(/\r?\n/);
        const start = Math.max(0, Math.min(offset, lines.length));
        const end = Math.min(lines.length, start + limit);
        const selected = lines.slice(start, end).join('\n');
        return {
            file_path: relativeToWorkspace(resolved),
            offset: start,
            limit: end - start,
            total_lines: lines.length,
            truncated,
            content: selected,
        };
    },
});
