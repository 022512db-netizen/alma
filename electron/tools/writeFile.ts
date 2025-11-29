import fs from 'node:fs/promises';
import path from 'node:path';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace } from './utils';

const writeFileInputSchema = z.object({
    path: z.string().describe('Target file path relative to the workspace'),
    content: z.string().describe('Text content to write'),
    createParents: z.boolean().default(true).optional(),
});

const writeFileOutputSchema = z.object({
    path: z.string(),
    bytesWritten: z.number(),
    updatedAt: z.string(),
});

export const writeFileTool = tool<z.infer<typeof writeFileInputSchema>, z.infer<typeof writeFileOutputSchema>>({
    description: 'Write (or create) a UTF-8 text file inside the workspace root.',
    inputSchema: zodSchema(writeFileInputSchema),
    outputSchema: zodSchema(writeFileOutputSchema),
    execute: async ({ path: targetPath, content, createParents = true }) => {
        const resolved = resolveWorkspacePath(targetPath);
        if (createParents) {
            await fs.mkdir(path.dirname(resolved), { recursive: true });
        }
        await fs.writeFile(resolved, content, 'utf8');
        return {
            path: relativeToWorkspace(resolved),
            bytesWritten: Buffer.byteLength(content, 'utf8'),
            updatedAt: new Date().toISOString(),
        };
    },
});
