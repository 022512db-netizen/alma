import fs from 'node:fs/promises';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, assertFileExists } from './utils';
import { applyHashlineEdits, HashlineMismatchError, type HashlineEdit, parseTag } from './hashline';

// ============================================================================
// Hashline Edit Tool
//
// Uses LINE#HASH references from read output instead of exact string matching.
// Based on the hashline approach from oh-my-pi (can1357/oh-my-pi).
// ============================================================================

const anchorSchema = z.string().describe('Line reference in LINE#ID format (e.g. "5#ZP") from the most recent read output');

const editOpSchema = z.object({
    op: z
        .enum(['replace', 'append', 'prepend'])
        .describe(
            'replace: rewrite lines at pos (single) or pos..end (range). ' +
                'append: insert new lines after pos (or at EOF if pos omitted). ' +
                'prepend: insert new lines before pos (or at BOF if pos omitted).'
        ),
    pos: anchorSchema.optional().describe('Anchor line reference. Required for replace, optional for append/prepend.'),
    end: anchorSchema.optional().describe('End of range (inclusive). Only for range replace.'),
    lines: z
        .array(z.string())
        .nullable()
        .optional()
        .describe('Replacement/insertion content. null or [] to delete lines. ' + 'Each string is one line with proper indentation.'),
});

const editInputSchema = z.object({
    path: z.string().describe('Path to the file to edit (relative to workspace or absolute)'),
    edits: z.array(editOpSchema).min(1).describe('Array of edit operations to apply (batched, bottom-up)'),
});

const editOutputSchema = z.object({
    result: z.string(),
    changed: z.boolean(),
    firstChangedLine: z.number().optional(),
});

export const editTool = tool<z.infer<typeof editInputSchema>, z.infer<typeof editOutputSchema>>({
    description: `Applies precise, surgical file edits by referencing LINE#ID tags from read output. Each tag uniquely identifies a line, so edits remain stable even when lines shift.

WORKFLOW:
1. Read the file first to get fresh LINE#ID tags.
2. Submit ONE edit call per file with ALL operations batched. Re-read between edit calls.
3. Use replace for changing existing lines, append/prepend for inserting new content.

OPERATIONS:
- replace: rewrite line at pos, or range pos..end (inclusive). lines=null to delete.
- append: insert lines after pos (omit pos for EOF).
- prepend: insert lines before pos (omit pos for BOF).

RULES:
- Tags MUST match the most recent read output exactly (LINE#ID format like "5#ZP").
- Anchor on declaration/header lines, not blank lines or lone closers like }.
- For append/prepend, lines must contain ONLY new content, not existing surrounding code.
- Match surrounding indentation exactly.
- If replacing a block that ends with }, include the closing } in the range (set end to include it).`,
    inputSchema: zodSchema(editInputSchema),
    outputSchema: zodSchema(editOutputSchema),
    execute: async ({ path, edits: rawEdits }) => {
        const resolved = resolveWorkspacePath(path);
        await assertFileExists(resolved);

        const original = await fs.readFile(resolved, 'utf8');
        const normalizedOriginal = original.replace(/\r\n/g, '\n').replace(/\r/g, '\n');

        // Parse edit operations
        const edits: HashlineEdit[] = rawEdits.map(rawEdit => {
            const lines = rawEdit.lines === null || rawEdit.lines === undefined ? [] : rawEdit.lines;

            switch (rawEdit.op) {
                case 'replace': {
                    if (!rawEdit.pos) {
                        throw new Error('replace requires a pos reference');
                    }
                    const pos = parseTag(rawEdit.pos);
                    const end = rawEdit.end ? parseTag(rawEdit.end) : undefined;
                    return { op: 'replace' as const, pos, end, lines };
                }
                case 'append': {
                    const pos = rawEdit.pos ? parseTag(rawEdit.pos) : undefined;
                    return { op: 'append' as const, pos, lines };
                }
                case 'prepend': {
                    const pos = rawEdit.pos ? parseTag(rawEdit.pos) : undefined;
                    return { op: 'prepend' as const, pos, lines };
                }
            }
        });

        try {
            const result = applyHashlineEdits(normalizedOriginal, edits);

            if (normalizedOriginal === result.lines) {
                let diagnostic = `No changes made to ${path}. The edits produced identical content.`;
                if (result.noopEdits && result.noopEdits.length > 0) {
                    const details = result.noopEdits.map(e => `Edit ${e.editIndex}: replacement for ${e.loc} is identical to current content`).join('\n');
                    diagnostic += `\n${details}\nRe-read the file to see the current state.`;
                }
                return {
                    result: diagnostic,
                    changed: false,
                };
            }

            // Restore original line endings
            let finalContent = result.lines;
            if (original.includes('\r\n')) {
                finalContent = finalContent.replace(/\n/g, '\r\n');
            }

            await fs.writeFile(resolved, finalContent, 'utf8');

            const addedLines = result.lines.split('\n').length - normalizedOriginal.split('\n').length;
            const warningText = result.warnings?.length ? `\nWarnings: ${result.warnings.join('; ')}` : '';

            return {
                result: `Applied ${edits.length} edit(s) to ${relativeToWorkspace(resolved)} (net ${addedLines >= 0 ? '+' : ''}${addedLines} lines)${warningText}`,
                changed: true,
                firstChangedLine: result.firstChangedLine,
            };
        } catch (err) {
            if (err instanceof HashlineMismatchError) {
                // Return the mismatch error with updated tags so the model can retry
                return {
                    result: err.message,
                    changed: false,
                };
            }
            throw err;
        }
    },
});
