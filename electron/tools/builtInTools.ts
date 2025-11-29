import fs from 'node:fs/promises';
import path from 'node:path';
import { exec as execCallback, spawn } from 'node:child_process';
import { promisify } from 'node:util';
import { performance } from 'node:perf_hooks';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';

const exec = promisify(execCallback);
const WORKSPACE_ROOT = process.env.APP_ROOT ? path.resolve(process.env.APP_ROOT) : path.resolve(process.cwd());
const DEFAULT_MAX_BYTES = 200_000;
type EntryType = 'file' | 'directory' | 'symlink' | 'other';

function ensureInsideWorkspace(resolved: string) {
    const normalizedRoot = path.resolve(WORKSPACE_ROOT);
    if (resolved === normalizedRoot) {
        return;
    }
    const rootWithSep = normalizedRoot.endsWith(path.sep) ? normalizedRoot : `${normalizedRoot}${path.sep}`;
    if (!resolved.startsWith(rootWithSep)) {
        throw new Error('Path is outside the workspace root.');
    }
}

function resolveWorkspacePath(targetPath: string): string {
    if (!targetPath || !targetPath.trim()) {
        throw new Error('Path is required.');
    }
    const resolved = path.resolve(WORKSPACE_ROOT, targetPath);
    ensureInsideWorkspace(resolved);
    return resolved;
}

function relativeToWorkspace(resolved: string): string {
    return path.relative(WORKSPACE_ROOT, resolved) || '.';
}

async function assertFileExists(resolved: string) {
    try {
        const stat = await fs.stat(resolved);
        if (!stat.isFile()) {
            throw new Error('Target path is not a file.');
        }
    } catch (error) {
        if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
            throw new Error('File does not exist.');
        }
        throw error;
    }
}

function truncateText(text: string, limit = DEFAULT_MAX_BYTES): { text: string; truncated: boolean } {
    if (text.length <= limit) {
        return { text, truncated: false };
    }
    return { text: `${text.slice(0, limit)}\n…`, truncated: true };
}

function nthIndexOf(source: string, search: string, occurrence: number): number {
    if (!search) return -1;
    let index = -1;
    for (let i = 0; i < occurrence; i++) {
        index = source.indexOf(search, index + 1);
        if (index === -1) break;
    }
    return index;
}

function formatDuration(start: number): number {
    return Math.round(performance.now() - start);
}

function spawnCommand(command: string, args: string[], cwd: string): Promise<{ stdout: string; stderr: string; exitCode: number }> {
    return new Promise((resolve, reject) => {
        const child = spawn(command, args, { cwd, stdio: ['ignore', 'pipe', 'pipe'] });
        let stdout = '';
        let stderr = '';
        child.stdout?.on('data', chunk => {
            stdout += chunk.toString();
        });
        child.stderr?.on('data', chunk => {
            stderr += chunk.toString();
        });
        child.on('error', error => reject(error));
        child.on('close', code => {
            resolve({ stdout, stderr, exitCode: code ?? 0 });
        });
    });
}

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
const readFileTool = tool<z.infer<typeof readFileInputSchema>, z.infer<typeof readFileOutputSchema>>({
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
const writeFileTool = tool<z.infer<typeof writeFileInputSchema>, z.infer<typeof writeFileOutputSchema>>({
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
const editFileTool = tool<z.infer<typeof editFileInputSchema>, z.infer<typeof editFileOutputSchema>>({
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

const listFilesInputSchema = z.object({
    path: z.string().default('.').optional(),
    limit: z.number().int().positive().max(500).optional().default(100),
});
const listFilesOutputSchema = z.object({
    path: z.string(),
    entries: z.array(
        z.object({
            name: z.string(),
            type: z.enum(['file', 'directory', 'symlink', 'other']),
            size: z.number().optional(),
            modifiedAt: z.string(),
        })
    ),
});
const listFilesTool = tool<z.infer<typeof listFilesInputSchema>, z.infer<typeof listFilesOutputSchema>>({
    description: 'List directory entries relative to the workspace root.',
    inputSchema: zodSchema(listFilesInputSchema),
    outputSchema: zodSchema(listFilesOutputSchema),
    execute: async ({ path: targetPath = '.', limit = 100 }) => {
        const resolved = resolveWorkspacePath(targetPath);
        let entries;
        try {
            entries = await fs.readdir(resolved, { withFileTypes: true });
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code === 'ENOTDIR') {
                const stat = await fs.stat(resolved);
                const entryType: EntryType = stat.isDirectory() ? 'directory' : stat.isSymbolicLink() ? 'symlink' : stat.isFile() ? 'file' : 'other';
                return {
                    path: relativeToWorkspace(resolved),
                    entries: [
                        {
                            name: path.basename(resolved),
                            type: entryType,
                            size: stat.size,
                            modifiedAt: stat.mtime.toISOString(),
                        },
                    ],
                };
            }
            throw error;
        }

        const detailed = await Promise.all(
            entries.slice(0, limit).map(async entry => {
                const entryPath = path.join(resolved, entry.name);
                const stat = await fs.stat(entryPath);
                const entryType: EntryType = entry.isDirectory() ? 'directory' : entry.isFile() ? 'file' : entry.isSymbolicLink() ? 'symlink' : 'other';
                return {
                    name: entry.name,
                    type: entryType,
                    size: stat.isDirectory() ? undefined : stat.size,
                    modifiedAt: stat.mtime.toISOString(),
                };
            })
        );

        return {
            path: relativeToWorkspace(resolved),
            entries: detailed,
        };
    },
});

const bashInputSchema = z.object({
    cmd: z.string().min(1),
    cwd: z.string().optional().describe('Relative directory to run in'),
    timeoutMs: z.number().int().positive().max(300_000).optional(),
});
const bashOutputSchema = z.object({
    cwd: z.string(),
    exitCode: z.number(),
    stdout: z.string(),
    stderr: z.string(),
    durationMs: z.number(),
});
const bashTool = tool<z.infer<typeof bashInputSchema>, z.infer<typeof bashOutputSchema>>({
    description: 'Execute shell commands inside the workspace. Use responsibly; stdout is truncated.',
    inputSchema: zodSchema(bashInputSchema),
    outputSchema: zodSchema(bashOutputSchema),
    execute: async ({ cmd, cwd = '.', timeoutMs = 120_000 }) => {
        const resolvedCwd = resolveWorkspacePath(cwd);
        const start = performance.now();
        try {
            const { stdout, stderr } = await exec(cmd, {
                cwd: resolvedCwd,
                timeout: timeoutMs,
                maxBuffer: 1024 * 1024 * 4,
                env: { ...process.env },
            });
            const limitedStdout = truncateText(stdout, 10_000).text;
            const limitedStderr = truncateText(stderr, 10_000).text;
            return {
                cwd: relativeToWorkspace(resolvedCwd),
                exitCode: 0,
                stdout: limitedStdout,
                stderr: limitedStderr,
                durationMs: formatDuration(start),
            };
        } catch (error) {
            const execError = error as NodeJS.ErrnoException & { stdout?: string; stderr?: string; code?: number };
            const stdout = execError.stdout ?? '';
            const stderr = execError.stderr ?? execError.message;
            return {
                cwd: relativeToWorkspace(resolvedCwd),
                exitCode: typeof execError.code === 'number' ? execError.code : 1,
                stdout: truncateText(stdout, 10_000).text,
                stderr: truncateText(stderr, 10_000).text,
                durationMs: formatDuration(start),
            };
        }
    },
});

const searchInputSchema = z.object({
    keyword: z.string().min(1),
    cwd: z.string().optional().default('.'),
    limit: z.number().int().positive().max(500).optional().default(100),
});
const searchOutputSchema = z.object({
    cwd: z.string(),
    matches: z.array(
        z.object({
            file: z.string(),
            line: z.number(),
            preview: z.string(),
        })
    ),
    engine: z.enum(['rg', 'grep']),
});
const searchTool = tool<z.infer<typeof searchInputSchema>, z.infer<typeof searchOutputSchema>>({
    description: 'Search for literal keywords in the workspace using ripgrep when available.',
    inputSchema: zodSchema(searchInputSchema),
    outputSchema: zodSchema(searchOutputSchema),
    execute: async ({ keyword, cwd = '.', limit = 100 }) => {
        const resolvedCwd = resolveWorkspacePath(cwd);
        try {
            const { stdout } = await spawnCommand(
                'rg',
                ['--line-number', '--color', 'never', '--no-heading', '--max-count', String(limit), '--fixed-strings', keyword, '.'],
                resolvedCwd
            );
            const matches = stdout
                .split('\n')
                .filter(Boolean)
                .map(line => {
                    const [fileLine, ...rest] = line.split(':');
                    const [lineNumberStr, ...contentParts] = rest;
                    const preview = contentParts.join(':');
                    return {
                        file: fileLine ? path.relative(WORKSPACE_ROOT, path.resolve(resolvedCwd, fileLine)) : '',
                        line: lineNumberStr ? Number(lineNumberStr) : 0,
                        preview: preview.trim(),
                    };
                })
                .slice(0, limit);
            return { cwd: relativeToWorkspace(resolvedCwd), matches, engine: 'rg' };
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code !== 'ENOENT') {
                throw error;
            }
        }

        const { stdout } = await spawnCommand('grep', ['-RIn', '--max-count', String(limit), keyword, '.'], resolvedCwd);
        const matches = stdout
            .split('\n')
            .filter(Boolean)
            .map(line => {
                const [file, lineNumberStr, ...contentParts] = line.split(':');
                return {
                    file: file ? path.relative(WORKSPACE_ROOT, path.resolve(resolvedCwd, file)) : '',
                    line: lineNumberStr ? Number(lineNumberStr) : 0,
                    preview: contentParts.join(':').trim(),
                };
            })
            .slice(0, limit);
        return { cwd: relativeToWorkspace(resolvedCwd), matches, engine: 'grep' };
    },
});

const webSearchInputSchema = z.object({
    query: z.string().min(2),
    maxResults: z.number().int().positive().max(10).optional().default(5),
});
const webSearchOutputSchema = z.object({
    query: z.string(),
    results: z.array(
        z.object({
            title: z.string(),
            url: z.string(),
            snippet: z.string().optional(),
        })
    ),
});
const webSearchTool = tool<z.infer<typeof webSearchInputSchema>, z.infer<typeof webSearchOutputSchema>>({
    description: 'Perform a lightweight DuckDuckGo search (no API key required).',
    inputSchema: zodSchema(webSearchInputSchema),
    outputSchema: zodSchema(webSearchOutputSchema),
    execute: async ({ query, maxResults = 5 }) => {
        const url = new URL('https://api.duckduckgo.com/');
        url.searchParams.set('q', query);
        url.searchParams.set('format', 'json');
        url.searchParams.set('no_redirect', '1');
        url.searchParams.set('skip_disambig', '1');
        const response = await fetch(url);
        if (!response.ok) {
            throw new Error(`DuckDuckGo search failed with status ${response.status}`);
        }
        const data = (await response.json()) as {
            RelatedTopics?: Array<{ Text?: string; FirstURL?: string; Name?: string; Topics?: Array<{ Text?: string; FirstURL?: string }> }>;
            AbstractText?: string;
            AbstractURL?: string;
        };
        const results: Array<{ title: string; url: string; snippet?: string }> = [];
        if (data.AbstractText && data.AbstractURL) {
            results.push({ title: data.AbstractText.slice(0, 80), url: data.AbstractURL, snippet: data.AbstractText });
        }
        for (const topic of data.RelatedTopics ?? []) {
            if (results.length >= maxResults) break;
            if (topic.Topics && topic.Topics.length > 0) {
                for (const nested of topic.Topics) {
                    if (results.length >= maxResults) break;
                    if (nested.FirstURL && nested.Text) {
                        results.push({ title: nested.Text, url: nested.FirstURL, snippet: nested.Text });
                    }
                }
            } else if (topic.FirstURL && topic.Text) {
                results.push({ title: topic.Text, url: topic.FirstURL, snippet: topic.Text });
            }
        }
        return { query, results: results.slice(0, maxResults) };
    },
});

const fetchInputSchema = z.object({
    url: z.string().url(),
    maxBytes: z.number().int().positive().max(500_000).optional().default(100_000),
});
const fetchOutputSchema = z.object({
    url: z.string(),
    status: z.number(),
    ok: z.boolean(),
    contentType: z.string().nullable(),
    bodyPreview: z.string(),
    truncated: z.boolean(),
});
const fetchUrlTool = tool<z.infer<typeof fetchInputSchema>, z.infer<typeof fetchOutputSchema>>({
    description: 'Fetch the raw text of a URL (GET only) with basic truncation.',
    inputSchema: zodSchema(fetchInputSchema),
    outputSchema: zodSchema(fetchOutputSchema),
    execute: async ({ url, maxBytes = 100_000 }) => {
        const response = await fetch(url);
        const reader = response.body?.getReader();
        const chunks: Uint8Array[] = [];
        let received = 0;
        let truncatedByLimit = false;
        if (reader) {
            // eslint-disable-next-line no-constant-condition
            while (true) {
                const { value, done } = await reader.read();
                if (done || !value) break;
                received += value.byteLength;
                if (received > maxBytes) {
                    const remaining = Math.max(0, maxBytes - (received - value.byteLength));
                    if (remaining > 0) {
                        chunks.push(value.subarray(0, remaining));
                    }
                    truncatedByLimit = true;
                    received = maxBytes;
                    break;
                }
                chunks.push(value);
            }
        } else {
            const buffer = await response.arrayBuffer();
            chunks.push(new Uint8Array(buffer.slice(0, maxBytes)));
            received = Math.min(buffer.byteLength, maxBytes);
            truncatedByLimit = buffer.byteLength > maxBytes;
        }
        const combined = Buffer.concat(chunks.map(chunk => Buffer.from(chunk)));
        const bodyPreview = combined.toString('utf8');
        const truncated = truncatedByLimit || (response.headers.has('content-length') && Number(response.headers.get('content-length')) > combined.byteLength);
        return {
            url,
            status: response.status,
            ok: response.ok,
            contentType: response.headers.get('content-type'),
            bodyPreview,
            truncated,
        };
    },
});

export const builtInTools = {
    read_file: readFileTool,
    write_file: writeFileTool,
    edit_file: editFileTool,
    ls: listFilesTool,
    bash: bashTool,
    search: searchTool,
    web_search: webSearchTool,
    fetch: fetchUrlTool,
} as const;

export type BuiltInToolSet = typeof builtInTools;
export { WORKSPACE_ROOT };
