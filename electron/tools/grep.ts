import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import path from 'node:path';
import fs from 'node:fs/promises';
import { resolveWorkspacePath, relativeToWorkspace, spawnCommand, coercedBoolean } from './utils';

const grepInputSchema = z.object({
    pattern: z.string().min(1),
    path: z.string().optional().default('.'),
    glob: z.string().optional(),
    type: z.string().optional(),
    output_mode: z.enum(['content', 'files_with_matches', 'count']).optional().default('files_with_matches'),
    '-i': coercedBoolean().optional(),
    '-n': coercedBoolean().optional(),
    '-A': z.number().int().nonnegative().optional(),
    '-B': z.number().int().nonnegative().optional(),
    '-C': z.number().int().nonnegative().optional(),
    multiline: coercedBoolean().optional(),
    head_limit: z.number().int().positive().optional(),
    offset: z.number().int().nonnegative().optional().default(0),
});

const matchSchema = z.object({
    file: z.string(),
    line: z.number(),
    preview: z.string(),
});

const grepOutputSchema = z.object({
    cwd: z.string(),
    pattern: z.string(),
    mode: z.enum(['content', 'files_with_matches', 'count']),
    matches: z.array(matchSchema).optional(),
    files: z.array(z.string()).optional(),
    counts: z.array(z.object({ file: z.string(), count: z.number() })).optional(),
    rawOutput: z.string().optional(),
    engine: z.literal('ripgrep'),
});

const parseContentOutput = (stdout: string, offset: number): z.infer<typeof matchSchema>[] => {
    const parsed: z.infer<typeof matchSchema>[] = [];
    for (const line of stdout.split('\n')) {
        if (!line.trim()) continue;
        const colonIndex = line.indexOf(':');
        if (colonIndex === -1) continue;
        const filePart = line.slice(0, colonIndex);
        const rest = line.slice(colonIndex + 1);
        const secondColon = rest.indexOf(':');
        if (secondColon === -1) continue;
        const lineNumber = Number(rest.slice(0, secondColon));
        if (Number.isNaN(lineNumber)) continue;
        const preview = rest.slice(secondColon + 1);
        parsed.push({ file: filePart, line: lineNumber, preview: preview.trim() });
    }
    return parsed.slice(offset);
};

export const grepTool = tool<z.infer<typeof grepInputSchema>, z.infer<typeof grepOutputSchema>>({
    description: 'Search file contents using ripgrep with optional glob/type filters.',
    inputSchema: zodSchema(grepInputSchema),
    outputSchema: zodSchema(grepOutputSchema),
    execute: async ({
        pattern,
        path: targetPath = '.',
        glob,
        type,
        output_mode = 'files_with_matches',
        '-i': ignoreCase,
        '-n': showLineNumbers,
        '-A': after,
        '-B': before,
        '-C': context,
        multiline,
        head_limit,
        offset = 0,
    }) => {
        const resolvedPath = resolveWorkspacePath(targetPath);

        // Validate the resolved path and handle file vs directory
        let cwd: string;
        let searchTarget = '.';
        try {
            const stat = await fs.stat(resolvedPath);
            if (stat.isFile()) {
                // If the path points to a file, use its parent directory as cwd
                // and restrict the search to that specific file
                cwd = path.dirname(resolvedPath);
                searchTarget = path.basename(resolvedPath);
            } else if (stat.isDirectory()) {
                cwd = resolvedPath;
            } else {
                throw new Error(`Path "${targetPath}" is neither a file nor a directory.`);
            }
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
                throw new Error(`Path "${targetPath}" does not exist.`);
            }
            throw error;
        }

        const args = ['--color', 'never'];
        if (ignoreCase) args.push('-i');
        if (showLineNumbers ?? output_mode === 'content') args.push('-n');
        if (typeof after === 'number') args.push('-A', String(after));
        if (typeof before === 'number') args.push('-B', String(before));
        if (typeof context === 'number') args.push('-C', String(context));
        if (multiline) args.push('-U');
        if (glob) args.push('--glob', glob);
        if (type) args.push('-t', type);
        if (head_limit) args.push('-m', String(head_limit));

        if (output_mode === 'files_with_matches') {
            args.push('-l');
        } else if (output_mode === 'count') {
            args.push('-c');
        }

        args.push(pattern);
        args.push(searchTarget);

        let stdout: string;
        let stderr: string;
        let exitCode: number;
        try {
            ({ stdout, stderr, exitCode } = await spawnCommand('rg', args, cwd));
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
                throw new Error('ripgrep (rg) is not installed or not available in PATH.');
            }
            throw error;
        }
        if (exitCode > 1) {
            throw new Error(stderr || 'ripgrep failed to execute');
        }

        if (output_mode === 'files_with_matches') {
            const files = stdout
                .split('\n')
                .map(line => line.trim())
                .filter(Boolean)
                .map(line => relativeToWorkspace(path.resolve(cwd, line)));
            return {
                cwd: relativeToWorkspace(cwd),
                pattern,
                mode: output_mode,
                files,
                engine: 'ripgrep',
            };
        }

        if (output_mode === 'count') {
            const counts = stdout
                .split('\n')
                .map(line => line.trim())
                .filter(Boolean)
                .map(line => {
                    const [file, countStr] = line.split(':');
                    return {
                        file: relativeToWorkspace(path.resolve(cwd, file)),
                        count: Number(countStr ?? '0'),
                    };
                });
            return {
                cwd: relativeToWorkspace(cwd),
                pattern,
                mode: output_mode,
                counts,
                engine: 'ripgrep',
            };
        }

        const matches = parseContentOutput(stdout, offset).map(match => ({
            file: relativeToWorkspace(path.resolve(cwd, match.file)),
            line: match.line,
            preview: match.preview,
        }));

        return {
            cwd: relativeToWorkspace(cwd),
            pattern,
            mode: output_mode,
            matches,
            rawOutput: stdout,
            engine: 'ripgrep',
        };
    },
});
