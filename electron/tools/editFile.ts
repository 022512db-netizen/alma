import fs from 'node:fs/promises';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, assertFileExists, nthIndexOf, truncateText } from './utils';

const editFileInputSchema = z.object({
    path: z.string(),
    oldText: z.string().min(1, 'oldText must not be empty'),
    newText: z.string().optional().default(''),
    occurrence: z.number().int().positive().optional().default(1),
});

const editFileOutputSchema = z.object({
    path: z.string(),
    replaced: z.boolean(),
    occurrence: z.number(),
    preview: z.string().optional(),
});

export const editFileTool = tool<z.infer<typeof editFileInputSchema>, z.infer<typeof editFileOutputSchema>>({
    description: 'Replace text inside a workspace file using simple find-and-replace.',
    inputSchema: zodSchema(editFileInputSchema),
    outputSchema: zodSchema(editFileOutputSchema),
    execute: async ({ path: targetPath, oldText, newText = '', occurrence = 1 }) => {
        const resolved = resolveWorkspacePath(targetPath);
        await assertFileExists(resolved);
        const original = await fs.readFile(resolved, 'utf8');
        const index = nthIndexOf(original, oldText, occurrence);
        if (index === -1) {
            return {
                path: relativeToWorkspace(resolved),
                replaced: false,
                occurrence,
                preview: truncateText(original, 400).text,
            };
        }
        const updated = `${original.slice(0, index)}${newText}${original.slice(index + oldText.length)}`;
        await fs.writeFile(resolved, updated, 'utf8');
        const preview = updated.slice(Math.max(0, index - 120), Math.min(updated.length, index + newText.length + 120));
        return {
            path: relativeToWorkspace(resolved),
            replaced: true,
            occurrence,
            preview,
        };
    },
});
