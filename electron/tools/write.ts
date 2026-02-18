import fs from 'node:fs/promises';
import path from 'node:path';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, coercedBoolean } from './utils';

const writeInputSchema = z.object({
    file_path: z.string(),
    content: z.string(),
    create_directories: coercedBoolean().optional().default(true),
});

const writeOutputSchema = z.object({
    file_path: z.string(),
    bytes_written: z.number(),
    updatedAt: z.string(),
});

export const writeTool = tool<z.infer<typeof writeInputSchema>, z.infer<typeof writeOutputSchema>>({
    description: 'Write (or overwrite) a file inside the workspace. Always inspect files before overwriting.',
    inputSchema: zodSchema(writeInputSchema),
    outputSchema: zodSchema(writeOutputSchema),
    execute: async ({ file_path, content, create_directories = true }) => {
        const resolved = resolveWorkspacePath(file_path);

        // Note: File snapshots are now created at the message level (before assistant generation)
        // for a more intuitive rollback experience

        if (create_directories) {
            await fs.mkdir(path.dirname(resolved), { recursive: true });
        }
        await fs.writeFile(resolved, content, 'utf8');
        return {
            file_path: relativeToWorkspace(resolved),
            bytes_written: Buffer.byteLength(content, 'utf8'),
            updatedAt: new Date().toISOString(),
        };
    },
});
