import fs from 'node:fs/promises';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, assertFileExists } from './utils';

const editInputSchema = z.object({
    file_path: z.string(),
    old_string: z.string().min(1),
    new_string: z.string().optional().default(''),
    replace_all: z.boolean().optional().default(false),
});

const editOutputSchema = z.object({
    file_path: z.string(),
    replacements: z.number(),
    changed: z.boolean(),
    preview: z.string().optional(),
    start_line: z.number().optional(),
});

export const editTool = tool<z.infer<typeof editInputSchema>, z.infer<typeof editOutputSchema>>({
    description: 'Perform search-and-replace operations inside a file. Always inspect the file with Read first.',
    inputSchema: zodSchema(editInputSchema),
    outputSchema: zodSchema(editOutputSchema),
    execute: async ({ file_path, old_string, new_string = '', replace_all = false }) => {
        const resolved = resolveWorkspacePath(file_path);
        await assertFileExists(resolved);
        const original = await fs.readFile(resolved, 'utf8');
        const occurrences = original.split(old_string).length - 1;
        if (occurrences === 0) {
            return {
                file_path: relativeToWorkspace(resolved),
                replacements: 0,
                changed: false,
                preview: original.slice(0, 400),
            };
        }
        let updated: string;
        let replacements = 1;
        let changeIndex = original.indexOf(old_string);
        // Calculate start line number (1-indexed)
        const startLine = original.slice(0, changeIndex).split('\n').length;
        if (replace_all) {
            updated = original.split(old_string).join(new_string);
            replacements = occurrences;
            changeIndex = new_string ? updated.indexOf(new_string) : changeIndex;
        } else {
            updated = `${original.slice(0, changeIndex)}${new_string}${original.slice(changeIndex + old_string.length)}`;
        }
        await fs.writeFile(resolved, updated, 'utf8');
        const anchorCandidate = new_string ? updated.indexOf(new_string) : changeIndex;
        const anchor = anchorCandidate >= 0 ? anchorCandidate : changeIndex;
        const snippetStart = Math.max(0, anchor - 200);
        const snippet = updated.slice(snippetStart, snippetStart + 400);
        return {
            file_path: relativeToWorkspace(resolved),
            replacements,
            changed: true,
            preview: snippet,
            start_line: startLine,
        };
    },
});
