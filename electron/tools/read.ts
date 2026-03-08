import fs from 'node:fs/promises';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, assertFileExists, isHashlineEnabled } from './utils';
import { computeLineHash } from './hashline';

const MAX_LINES = 2000;
const MAX_BYTES = 50 * 1024; // 50KB per read

const readInputSchema = z.object({
    file_path: z.string().describe('Path to the file to read (relative to workspace or absolute)'),
    offset: z.number().int().nonnegative().optional().default(1).describe('Line number to start reading from (1-indexed). Default: 1'),
    limit: z.number().int().positive().max(10000).optional().describe(`Maximum number of lines to read. Default/max: ${MAX_LINES}`),
});

const readOutputSchema = z.object({
    content: z.string(),
});

export const readTool = tool<z.infer<typeof readInputSchema>, z.infer<typeof readOutputSchema>>({
    description: `Read text from a file. Output is truncated to ${MAX_LINES} lines or ${MAX_BYTES / 1024}KB (whichever is hit first). Use offset/limit for large files. When you need the full file, continue with offset until complete.`,
    inputSchema: zodSchema(readInputSchema),
    outputSchema: zodSchema(readOutputSchema),
    execute: async ({ file_path, offset = 1, limit }) => {
        const resolved = resolveWorkspacePath(file_path);
        await assertFileExists(resolved);
        const buffer = await fs.readFile(resolved);
        const totalBytes = buffer.byteLength;

        // Check if single-line file exceeds byte limit
        if (totalBytes > MAX_BYTES) {
            const text = buffer.toString('utf8');
            const firstNewline = text.indexOf('\n');
            if (firstNewline === -1 || firstNewline > MAX_BYTES) {
                const sizeKB = (totalBytes / 1024).toFixed(1);
                const limitKB = (MAX_BYTES / 1024).toFixed(1);
                return {
                    content: `[File is ${sizeKB}KB, exceeds ${limitKB}KB line limit. Use bash: head -c ${MAX_BYTES} ${file_path}]`,
                };
            }
        }

        const text = buffer.toString('utf8');
        const allLines = text.split(/\r?\n/);
        const totalLines = allLines.length;

        // Convert 1-indexed offset to 0-indexed
        const startIdx = Math.max(0, Math.min(offset - 1, totalLines));
        const effectiveLimit = Math.min(limit || MAX_LINES, MAX_LINES);
        const endIdx = Math.min(totalLines, startIdx + effectiveLimit);
        const selected = allLines.slice(startIdx, endIdx);

        // Optionally format with hashline tags: LINE#HASH:content
        const outputLines = isHashlineEnabled()
            ? selected.map((line, i) => {
                  const lineNum = startIdx + i + 1; // 1-indexed
                  const hash = computeLineHash(lineNum, line);
                  return `${lineNum}#${hash}:${line}`;
              })
            : selected;

        // Check byte size of selected content
        let content = outputLines.join('\n');
        let truncatedByBytes = false;
        if (Buffer.byteLength(content, 'utf8') > MAX_BYTES) {
            const encoded = Buffer.from(content, 'utf8');
            content = encoded.subarray(0, MAX_BYTES).toString('utf8');
            if (content.charCodeAt(content.length - 1) >= 0xd800) {
                content = content.slice(0, -1);
            }
            truncatedByBytes = true;
        }

        // Add continuation hint if there are more lines
        const shownEnd = endIdx;
        const hasMore = shownEnd < totalLines || truncatedByBytes;
        if (hasMore) {
            const nextOffset = shownEnd + 1;
            content += `\n\n[Showing lines ${startIdx + 1}-${shownEnd} of ${totalLines}.${truncatedByBytes ? ' (truncated by size)' : ''} Use offset=${nextOffset} to continue.]`;
        }

        return { content };
    },
});
