import { memo, useMemo, useCallback, useRef, useState, useEffect } from 'react';
import useSWR from 'swr';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { GitCommitDetail as GitCommitDetailType } from '@/types/git';
import { Button } from '@/components/ui/button';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { X, Loader2 } from 'lucide-react';
import { formatDistanceToNow } from 'date-fns';
import { highlightCode } from '@/lib/shikiHighlighter';
import { useTheme } from '@/hooks/useTheme';

interface GitCommitDetailProps {
    workspaceId: string;
    hash: string;
    onClose: () => void;
}

interface DiffFile {
    path: string;
    additions: number;
    deletions: number;
    chunks: DiffChunk[];
}

interface DiffChunk {
    header: string;
    lines: DiffLine[];
}

interface DiffLine {
    type: 'context' | 'addition' | 'deletion' | 'header';
    content: string;
    highlightedHtml?: string;
}

// Map file extensions to language identifiers
function getLanguageFromPath(filePath: string): string {
    const ext = filePath.split('.').pop()?.toLowerCase();
    const languageMap: Record<string, string> = {
        js: 'javascript',
        jsx: 'jsx',
        ts: 'typescript',
        tsx: 'tsx',
        py: 'python',
        rb: 'ruby',
        go: 'go',
        rs: 'rust',
        java: 'java',
        kt: 'kotlin',
        swift: 'swift',
        c: 'c',
        cpp: 'cpp',
        h: 'c',
        hpp: 'cpp',
        cs: 'csharp',
        php: 'php',
        html: 'html',
        css: 'css',
        scss: 'scss',
        sass: 'sass',
        less: 'less',
        json: 'json',
        yaml: 'yaml',
        yml: 'yaml',
        xml: 'xml',
        md: 'markdown',
        sql: 'sql',
        sh: 'bash',
        bash: 'bash',
        zsh: 'bash',
        ps1: 'powershell',
        dockerfile: 'docker',
        toml: 'toml',
        ini: 'ini',
        vim: 'vim',
        lua: 'lua',
        r: 'r',
        scala: 'scala',
        clj: 'clojure',
        ex: 'elixir',
        exs: 'elixir',
        erl: 'erlang',
        hs: 'haskell',
        ml: 'ocaml',
        fs: 'fsharp',
        graphql: 'graphql',
        gql: 'graphql',
        vue: 'vue',
        svelte: 'svelte',
    };
    return languageMap[ext || ''] || 'text';
}

// Parse Shiki HTML output to extract individual line HTML
function parseShikiLines(html: string): string[] {
    const codeMatch = html.match(/<code[^>]*>([\s\S]*?)<\/code>/);
    if (!codeMatch) return [];

    const codeContent = codeMatch[1];
    const lineStartRegex = /<span class="line"[^>]*>/g;
    let match;
    const starts: number[] = [];

    while ((match = lineStartRegex.exec(codeContent)) !== null) {
        starts.push(match.index);
    }

    const lines: string[] = [];
    for (let i = 0; i < starts.length; i++) {
        const start = starts[i];
        const end = i + 1 < starts.length ? starts[i + 1] : codeContent.length;
        let line = codeContent.slice(start, end).trim();
        if (!line.endsWith('</span>')) {
            const lastSpanClose = line.lastIndexOf('</span>');
            if (lastSpanClose !== -1) {
                line = line.slice(0, lastSpanClose + 7);
            }
        }
        // Extract inner content from the line span
        const innerMatch = line.match(/<span class="line"[^>]*>([\s\S]*)<\/span>$/);
        if (innerMatch) {
            lines.push(innerMatch[1]);
        } else {
            lines.push(line);
        }
    }

    return lines;
}

function parseDiff(diff: string): DiffFile[] {
    const files: DiffFile[] = [];
    const parts = diff.split(/^diff --git /m).filter(Boolean);

    for (const part of parts) {
        const lines = ('diff --git ' + part).split('\n');
        const headerMatch = lines[0].match(/^diff --git a\/(.*) b\/(.*)$/);
        if (!headerMatch) continue;

        const path = headerMatch[2];
        const file: DiffFile = {
            path,
            additions: 0,
            deletions: 0,
            chunks: [],
        };

        let currentChunk: DiffChunk | null = null;

        for (let i = 1; i < lines.length; i++) {
            const line = lines[i];

            // Skip metadata lines
            if (
                line.startsWith('index ') ||
                line.startsWith('---') ||
                line.startsWith('+++') ||
                line.startsWith('new file') ||
                line.startsWith('deleted file')
            ) {
                continue;
            }

            // Chunk header
            if (line.startsWith('@@')) {
                if (currentChunk) {
                    file.chunks.push(currentChunk);
                }
                currentChunk = {
                    header: line,
                    lines: [],
                };
                continue;
            }

            if (!currentChunk) continue;

            if (line.startsWith('+')) {
                file.additions++;
                currentChunk.lines.push({ type: 'addition', content: line.substring(1) });
            } else if (line.startsWith('-')) {
                file.deletions++;
                currentChunk.lines.push({ type: 'deletion', content: line.substring(1) });
            } else if (line.startsWith(' ') || line === '') {
                currentChunk.lines.push({ type: 'context', content: line.substring(1) || '' });
            }
        }

        if (currentChunk) {
            file.chunks.push(currentChunk);
        }

        files.push(file);
    }

    return files;
}

// Generate a visual bar for additions/deletions like git's output
function generateStatBar(additions: number, deletions: number, maxWidth: number = 20): { bar: string; total: number } {
    const total = additions + deletions;
    if (total === 0) return { bar: '', total: 0 };

    const scale = Math.min(1, maxWidth / total);
    const addBars = Math.round(additions * scale) || (additions > 0 ? 1 : 0);
    const delBars = Math.round(deletions * scale) || (deletions > 0 ? 1 : 0);

    return {
        bar: '+'.repeat(addBars) + '-'.repeat(delBars),
        total,
    };
}

export const GitCommitDetail = memo(function GitCommitDetail({ workspaceId, hash, onClose }: GitCommitDetailProps) {
    const fileRefs = useRef<Map<string, HTMLDivElement>>(new Map());
    const scrollAreaRef = useRef<HTMLDivElement>(null);
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    // State for highlighted lines per file
    const [highlightedFilesMap, setHighlightedFilesMap] = useState<Map<string, string[]>>(new Map());

    const { data, isLoading, error } = useSWR<GitCommitDetailType>(
        workspaceId && hash ? ['git-commit-detail', workspaceId, hash] : null,
        () => workspaceApiClient.getCommitDetail(workspaceId, hash),
        {
            revalidateOnFocus: false,
            dedupingInterval: 10000,
        }
    );

    const parsedDiff = useMemo(() => {
        if (!data?.diff) return [];
        return parseDiff(data.diff);
    }, [data?.diff]);

    const totalStats = useMemo(() => {
        return parsedDiff.reduce(
            (acc, file) => ({
                additions: acc.additions + file.additions,
                deletions: acc.deletions + file.deletions,
            }),
            { additions: 0, deletions: 0 }
        );
    }, [parsedDiff]);

    // Highlight all files in the diff
    useEffect(() => {
        if (parsedDiff.length === 0) {
            setHighlightedFilesMap(new Map());
            return;
        }

        const highlightFiles = async () => {
            const newMap = new Map<string, string[]>();

            for (const file of parsedDiff) {
                const language = getLanguageFromPath(file.path);
                // Combine all lines from all chunks into a single code block
                const allLines: string[] = [];
                for (const chunk of file.chunks) {
                    for (const line of chunk.lines) {
                        allLines.push(line.content);
                    }
                }

                if (allLines.length === 0) continue;

                try {
                    const code = allLines.join('\n');
                    const html = await highlightCode(code, language, isDark);
                    const highlightedLines = parseShikiLines(html);
                    newMap.set(file.path, highlightedLines);
                } catch (err) {
                    console.error('Failed to highlight file:', file.path, err);
                    // Use plain text as fallback
                    newMap.set(
                        file.path,
                        allLines.map(line => line.replace(/</g, '&lt;').replace(/>/g, '&gt;'))
                    );
                }
            }

            setHighlightedFilesMap(newMap);
        };

        highlightFiles();
    }, [parsedDiff, isDark]);

    const handleFileClick = useCallback((path: string) => {
        const element = fileRefs.current.get(path);
        if (element) {
            element.scrollIntoView({ behavior: 'smooth', block: 'start' });
        }
    }, []);

    const setFileRef = useCallback((path: string, element: HTMLDivElement | null) => {
        if (element) {
            fileRefs.current.set(path, element);
        } else {
            fileRefs.current.delete(path);
        }
    }, []);

    if (isLoading) {
        return (
            <div className="h-full flex items-center justify-center text-muted-foreground">
                <Loader2 className="size-4 animate-spin mr-2" />
                Loading commit details...
            </div>
        );
    }

    if (error || !data) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground gap-2">
                <p className="text-sm">Failed to load commit details</p>
                <Button variant="outline" size="sm" onClick={onClose}>
                    Close
                </Button>
            </div>
        );
    }

    const timeAgo = formatDistanceToNow(new Date(data.date), { addSuffix: true });

    return (
        <div className="h-full flex flex-col">
            {/* Header */}
            <div className="flex items-center justify-between p-3 border-b">
                <div className="flex items-center gap-2">
                    <code className="text-xs font-mono text-primary">{data.shortHash}</code>
                    <span className="text-xs text-muted-foreground">{timeAgo}</span>
                </div>
                <Button variant="ghost" size="icon" className="size-6" onClick={onClose}>
                    <X className="size-4" />
                </Button>
            </div>

            <OverflowContainer className="flex-1 min-h-0" ref={scrollAreaRef}>
                <div className="p-3 space-y-4">
                    {/* Commit info */}
                    <div className="space-y-2">
                        <h3 className="text-sm font-medium">{data.message}</h3>
                        {data.body && <p className="text-sm text-muted-foreground whitespace-pre-wrap">{data.body}</p>}
                        <div className="flex items-center gap-4 text-xs text-muted-foreground">
                            <span>{data.author}</span>
                            <span className="text-muted-foreground/70">&lt;{data.authorEmail}&gt;</span>
                        </div>
                    </div>

                    {/* File list with stats */}
                    {parsedDiff.length > 0 && (
                        <div className="border rounded-md overflow-hidden bg-muted/30">
                            <div className="text-xs font-mono">
                                {parsedDiff.map((file, index) => {
                                    const { bar, total } = generateStatBar(file.additions, file.deletions);
                                    return (
                                        <button
                                            key={index}
                                            className="w-full flex items-center gap-2 px-3 py-1 hover:bg-muted/50 text-left transition-colors"
                                            onClick={() => handleFileClick(file.path)}
                                        >
                                            <span className="flex-1 truncate text-primary/90 hover:underline">{file.path}</span>
                                            <span className="text-muted-foreground shrink-0">|</span>
                                            <span className="w-8 text-right text-muted-foreground shrink-0">{total}</span>
                                            <span className="shrink-0">
                                                <span className="text-green-500">{bar.replace(/-/g, '')}</span>
                                                <span className="text-red-500">{bar.replace(/\+/g, '')}</span>
                                            </span>
                                        </button>
                                    );
                                })}
                            </div>
                            {/* Summary line */}
                            <div className="px-3 py-1.5 border-t text-xs text-muted-foreground">
                                {parsedDiff.length} file{parsedDiff.length !== 1 ? 's' : ''} changed
                                {totalStats.additions > 0 && (
                                    <span>
                                        ,{' '}
                                        <span className="text-green-500">
                                            {totalStats.additions} insertion{totalStats.additions !== 1 ? 's' : ''}(+)
                                        </span>
                                    </span>
                                )}
                                {totalStats.deletions > 0 && (
                                    <span>
                                        ,{' '}
                                        <span className="text-red-500">
                                            {totalStats.deletions} deletion{totalStats.deletions !== 1 ? 's' : ''}(-)
                                        </span>
                                    </span>
                                )}
                            </div>
                        </div>
                    )}

                    {/* Diff sections */}
                    <div className="space-y-4">
                        {parsedDiff.map((file, fileIndex) => {
                            const highlightedLines = highlightedFilesMap.get(file.path) || [];
                            let globalLineIndex = 0;

                            return (
                                <div key={fileIndex} ref={el => setFileRef(file.path, el)} className="border rounded-md overflow-hidden">
                                    {/* File header */}
                                    <div className="flex items-center justify-between px-3 py-1.5 bg-muted/50 border-b">
                                        <span className="text-xs font-mono truncate">{file.path}</span>
                                        <div className="flex items-center gap-2 text-xs">
                                            <span className="text-green-500">+{file.additions}</span>
                                            <span className="text-red-500">-{file.deletions}</span>
                                        </div>
                                    </div>

                                    {/* Chunks */}
                                    <div className="text-xs font-mono">
                                        {file.chunks.map((chunk, chunkIndex) => (
                                            <div key={chunkIndex}>
                                                {/* Chunk header */}
                                                <div className="px-3 py-1 bg-blue-500/10 text-blue-400">{chunk.header}</div>

                                                {/* Lines */}
                                                {chunk.lines.map((line, lineIndex) => {
                                                    const currentIndex = globalLineIndex++;
                                                    const highlightedHtml = highlightedLines[currentIndex];

                                                    return (
                                                        <div
                                                            key={lineIndex}
                                                            className={`px-3 py-0.5 whitespace-pre ${
                                                                line.type === 'addition' ? 'bg-green-500/10' : line.type === 'deletion' ? 'bg-red-500/10' : ''
                                                            }`}
                                                        >
                                                            <span
                                                                className={`select-none mr-2 ${
                                                                    line.type === 'addition'
                                                                        ? 'text-green-500'
                                                                        : line.type === 'deletion'
                                                                          ? 'text-red-500'
                                                                          : 'text-muted-foreground/50'
                                                                }`}
                                                            >
                                                                {line.type === 'addition' ? '+' : line.type === 'deletion' ? '-' : ' '}
                                                            </span>
                                                            {highlightedHtml ? (
                                                                <span dangerouslySetInnerHTML={{ __html: highlightedHtml }} />
                                                            ) : (
                                                                <span className="text-muted-foreground">{line.content}</span>
                                                            )}
                                                        </div>
                                                    );
                                                })}
                                            </div>
                                        ))}
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                </div>
            </OverflowContainer>
        </div>
    );
});
