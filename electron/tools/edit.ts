import fs from 'node:fs/promises';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, relativeToWorkspace, assertFileExists, coercedBoolean } from './utils';

// ============================================================================
// Fuzzy Matching Utilities (ported from avante.nvim)
// ============================================================================

/**
 * Normalize line endings to Unix style (\n)
 * This handles Windows (\r\n) vs Unix (\n) line ending differences
 */
function normalizeLineEndings(str: string): string {
    return str.replace(/\r\n/g, '\n').replace(/\r/g, '\n');
}

/**
 * Remove trailing whitespace (including \r) from a string
 */
function trimTrailingSpace(str: string): string {
    return str.replace(/[ \t\r]+$/, '');
}

/**
 * Remove ALL whitespace from a string
 */
function trimAllSpace(str: string): string {
    return str.replace(/\s+/g, '');
}

/**
 * Normalize escape sequences that LLMs often generate incorrectly
 */
function trimEscapes(str: string): string {
    return str
        .replace(/\/\/n/g, '/n')
        .replace(/\/\/r/g, '/r')
        .replace(/\/\/t/g, '/t')
        .replace(/\/"/g, '"')
        .replace(/\\"/g, '"')
        .replace(/\\n/g, '\n')
        .replace(/\\r/g, '\r')
        .replace(/\\t/g, '\t');
}

type CompareFn = (lineA: string, lineB: string) => boolean;

/**
 * Try to find a contiguous match of target_lines within original_lines
 * using the provided comparison function.
 * Returns [startLine, endLine] (0-indexed) or null if not found.
 */
function tryFindMatch(originalLines: string[], targetLines: string[], compareFn: CompareFn): { startLine: number; endLine: number } | null {
    if (targetLines.length === 0) return null;
    if (originalLines.length < targetLines.length) return null;

    for (let i = 0; i <= originalLines.length - targetLines.length; i++) {
        let match = true;
        for (let j = 0; j < targetLines.length; j++) {
            if (!compareFn(originalLines[i + j], targetLines[j])) {
                match = false;
                break;
            }
        }
        if (match) {
            return { startLine: i, endLine: i + targetLines.length - 1 };
        }
    }
    return null;
}

/**
 * Fuzzy match with 5-level progressive fallback strategy:
 * 1. Exact match (character-perfect)
 * 2. Trim trailing spaces from both lines
 * 3. Remove ALL whitespace from both lines
 * 4. Normalize escape sequences in target
 * 5. Normalize escape sequences + remove all whitespace
 *
 * Returns the matched range or null if no match found.
 */
function fuzzyMatch(originalLines: string[], targetLines: string[]): { startLine: number; endLine: number } | null {
    // Level 1: Exact match
    let result = tryFindMatch(originalLines, targetLines, (a, b) => a === b);
    if (result) return result;

    // Level 2: Trim trailing spaces
    result = tryFindMatch(originalLines, targetLines, (a, b) => trimTrailingSpace(a) === trimTrailingSpace(b));
    if (result) return result;

    // Level 3: Remove all whitespace
    result = tryFindMatch(originalLines, targetLines, (a, b) => trimAllSpace(a) === trimAllSpace(b));
    if (result) return result;

    // Level 4: Normalize escape sequences in target
    result = tryFindMatch(originalLines, targetLines, (a, b) => a === trimEscapes(b));
    if (result) return result;

    // Level 5: Normalize escapes + remove all whitespace
    result = tryFindMatch(originalLines, targetLines, (a, b) => trimAllSpace(a) === trimAllSpace(trimEscapes(b)));
    return result;
}

// ============================================================================
// Edit Tool Implementation
// ============================================================================

const editInputSchema = z.object({
    file_path: z.string(),
    old_string: z.string().min(1),
    new_string: z.string().optional().default(''),
    replace_all: coercedBoolean().optional().default(false),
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

        // Note: File snapshots are now created at the message level (before assistant generation)
        // for a more intuitive rollback experience

        const original = await fs.readFile(resolved, 'utf8');

        // First try exact match
        let occurrences = original.split(old_string).length - 1;

        // If exact match failed, try with normalized line endings (Windows \r\n vs Unix \n)
        let normalizedOldString = old_string;
        let useNormalized = false;
        if (occurrences === 0) {
            normalizedOldString = normalizeLineEndings(old_string);
            const normalizedOriginal = normalizeLineEndings(original);
            occurrences = normalizedOriginal.split(normalizedOldString).length - 1;
            useNormalized = occurrences > 0;
        }

        if (occurrences === 0) {
            // Exact match failed (even with normalized line endings), try fuzzy matching
            // Split by \n after normalizing to handle both Windows and Unix line endings
            const normalizedOriginal = normalizeLineEndings(original);
            const originalLines = normalizedOriginal.split('\n');
            const targetLines = normalizeLineEndings(old_string).split('\n');
            const matchResult = fuzzyMatch(originalLines, targetLines);

            if (!matchResult) {
                // No match found even with fuzzy matching
                return {
                    file_path: relativeToWorkspace(resolved),
                    replacements: 0,
                    changed: false,
                    preview: original.slice(0, 400),
                };
            }

            // Fuzzy match found - perform the replacement
            const { startLine, endLine } = matchResult;

            // Detect original file's line ending style to preserve it
            const originalLineEnding = original.includes('\r\n') ? '\r\n' : '\n';

            // Prepare new lines, removing trailing spaces from each line (like avante.nvim does)
            const newLines = normalizeLineEndings(new_string)
                .split('\n')
                .map(line => line.replace(/\s+$/, ''));

            // Build the updated content
            const beforeLines = originalLines.slice(0, startLine);
            const afterLines = originalLines.slice(endLine + 1);
            const updatedLines = [...beforeLines, ...newLines, ...afterLines];
            let updated = updatedLines.join('\n');

            // Restore original line endings if the file used \r\n
            if (originalLineEnding === '\r\n') {
                updated = updated.replace(/\n/g, '\r\n');
            }

            await fs.writeFile(resolved, updated, 'utf8');

            // Calculate preview around the change
            const changeIndex = beforeLines.join('\n').length + (beforeLines.length > 0 ? 1 : 0);
            const anchorCandidate = new_string ? updated.indexOf(newLines[0]) : changeIndex;
            const anchor = anchorCandidate >= 0 ? anchorCandidate : changeIndex;
            const snippetStart = Math.max(0, anchor - 200);
            const snippet = updated.slice(snippetStart, snippetStart + 400);

            return {
                file_path: relativeToWorkspace(resolved),
                replacements: 1,
                changed: true,
                preview: snippet,
                start_line: startLine + 1, // Convert to 1-indexed
            };
        }

        // Exact match found - use original logic
        let updated: string;
        let replacements = 1;

        // Determine which strings to use for matching and replacement
        const searchString = useNormalized ? normalizedOldString : old_string;
        const workingContent = useNormalized ? normalizeLineEndings(original) : original;

        // Detect original file's line ending style to preserve it
        const originalLineEnding = original.includes('\r\n') ? '\r\n' : '\n';
        // Normalize new_string to use the same line ending as the original file
        const normalizedNewString = useNormalized ? normalizeLineEndings(new_string).replace(/\n/g, originalLineEnding) : new_string;

        let changeIndex = workingContent.indexOf(searchString);
        // Calculate start line number (1-indexed)
        const startLine = workingContent.slice(0, changeIndex).split('\n').length;
        if (replace_all) {
            updated = workingContent.split(searchString).join(normalizedNewString);
            replacements = occurrences;
            changeIndex = normalizedNewString ? updated.indexOf(normalizedNewString) : changeIndex;
        } else {
            updated = `${workingContent.slice(0, changeIndex)}${normalizedNewString}${workingContent.slice(changeIndex + searchString.length)}`;
        }
        // If we normalized for matching, restore original line endings for unchanged parts
        if (useNormalized && originalLineEnding === '\r\n') {
            // The workingContent was normalized to \n, so we need to convert back to \r\n
            updated = updated.replace(/\n/g, '\r\n');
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
