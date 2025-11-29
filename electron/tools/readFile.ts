import fs from 'node:fs/promises';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, assertFileExists, DEFAULT_MAX_BYTES } from './utils';

const readFileInputSchema = z.object({
    path: z.string().describe('Path relative to the workspace root'),
    range: z
        .object({
            startLine: z.number().int().positive().optional(),
            endLine: z.number().int().positive().optional(),
        })
        .optional(),
    maxBytes: z.number().int().positive().max(1_000_000).optional(),
});

const readFileOutputSchema = z.object({
    path: z.string(),
    content: z.string(),
    startLine: z.number(),
    endLine: z.number(),
    totalLines: z.number(),
    truncated: z.boolean(),
});

export const readFileTool = tool<z.infer<typeof readFileInputSchema>, z.infer<typeof readFileOutputSchema>>({
    description: 'Read UTF-8 files from the workspace. Optionally provide line ranges to limit the output.',
    inputSchema: zodSchema(readFileInputSchema),
    outputSchema: zodSchema(readFileOutputSchema),
    execute: async ({ path: targetPath, range, maxBytes = DEFAULT_MAX_BYTES }) => {
        const resolved = resolveWorkspacePath(targetPath);
        await assertFileExists(resolved);
        const buffer = await fs.readFile(resolved);
        const truncated = buffer.byteLength > maxBytes;
        const slicedBuffer = truncated ? buffer.subarray(0, maxBytes) : buffer;
        const text = slicedBuffer.toString('utf8');
        const lines = text.split(/\r?\n/);
        const startLine = Math.max(1, range?.startLine ?? 1);
        const endLine = Math.max(startLine, Math.min(lines.length, range?.endLine ?? lines.length));
        const selected = lines.slice(startLine - 1, endLine).join('\n');
        return {
            path: relativeToWorkspace(resolved),
            content: selected,
            startLine,
            endLine,
            totalLines: lines.length,
            truncated,
        };
    },
});
