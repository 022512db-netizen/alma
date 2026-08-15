import { memo, useMemo, useState, useEffect } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { Button } from '@/components/ui/button';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { X, Loader2 } from 'lucide-react';
import { highlightCode } from '@/lib/shikiHighlighter';
import { useTheme } from '@/hooks/useTheme';

interface GitFileDiffProps {
    workspaceId: string;
    filePath: string;
    staged: boolean;
    onClose: () => void;
}

interface DiffChunk {
    header: string;
    lines: DiffLine[];
}

interface DiffLine {
    type: 'context' | 'addition' | 'deletion' | 'header';
    content: string;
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

function parseSingleFileDiff(diff: string): { additions: number; deletions: number; chunks: DiffChunk[] } {
    const result = {
        additions: 0,
        deletions: 0,
        chunks: [] as DiffChunk[],
    };

    const lines = diff.split('\n');
    let currentChunk: DiffChunk | null = null;

    for (const line of lines) {
        // Skip metadata lines
        if (
            line.startsWith('diff --git') ||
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
                result.chunks.push(currentChunk);
            }
            currentChunk = {
                header: line,
                lines: [],
            };
            continue;
        }

        if (!currentChunk) continue;

        if (line.startsWith('+')) {
            result.additions++;
            currentChunk.lines.push({ type: 'addition', content: line.substring(1) });
        } else if (line.startsWith('-')) {
            result.deletions++;
            currentChunk.lines.push({ type: 'deletion', content: line.substring(1) });
        } else if (line.startsWith(' ') || line === '') {
            currentChunk.lines.push({ type: 'context', content: line.substring(1) || '' });
        }
    }

    if (currentChunk) {
        result.chunks.push(currentChunk);
    }

    return result;
}

export const GitFileDiff = memo(function GitFileDiff({ workspaceId, filePath, staged, onClose }: GitFileDiffProps) {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const [highlightedLines, setHighlightedLines] = useState<string[]>([]);

    const { data, isLoading, error } = useSWR<{ diff: string }>(
        workspaceId && filePath ? ['git-file-diff', workspaceId, filePath, staged] : null,
        () => workspaceApiClient.getGitDiff(workspaceId, filePath, staged),
        {
            revalidateOnFocus: false,
            dedupingInterval: 5000,
        }
    );

    const parsedDiff = useMemo(() => {
        if (!data?.diff) return null;
        return parseSingleFileDiff(data.diff);
    }, [data?.diff]);

    // Highlight the diff content
    useEffect(() => {
        if (!parsedDiff || parsedDiff.chunks.length === 0) {
            setHighlightedLines([]);
            return;
        }

        const highlightDiff = async () => {
            const language = getLanguageFromPath(filePath);
            const allLines: string[] = [];

            for (const chunk of parsedDiff.chunks) {
                for (const line of chunk.lines) {
                    allLines.push(line.content);
                }
            }

            if (allLines.length === 0) {
                setHighlightedLines([]);
                return;
            }

            try {
                const code = allLines.join('\n');
                const html = await highlightCode(code, language, isDark);
                const lines = parseShikiLines(html);
                setHighlightedLines(lines);
            } catch (err) {
                console.error('Failed to highlight diff:', err);
                // Fallback to plain text
                setHighlightedLines(allLines.map(line => line.replace(/</g, '&lt;').replace(/>/g, '&gt;')));
            }
        };

        highlightDiff();
    }, [parsedDiff, filePath, isDark]);

    if (isLoading) {
        return (
            <div className="h-full flex items-center justify-center text-muted-foreground">
                <Loader2 className="size-4 animate-spin mr-2" />
                {i18n.t('artifactsUi.loadingDiff')}
            </div>
        );
    }

    if (error || !data) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground gap-2">
                <p className="text-sm">{i18n.t('artifactsUi.failedDiff')}</p>
                <Button variant="outline" size="sm" onClick={onClose}>
                    {i18n.t('common.close')}
                </Button>
            </div>
        );
    }

    if (!parsedDiff || parsedDiff.chunks.length === 0) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground gap-2">
                <p className="text-sm">{i18n.t('artifactsUi.noChanges')}</p>
                <Button variant="outline" size="sm" onClick={onClose}>
                    {i18n.t('common.close')}
                </Button>
            </div>
        );
    }

    const fileName = filePath.split('/').pop() ?? filePath;

    let globalLineIndex = 0;

    return (
        <div className="h-full flex flex-col">
            {/* Header */}
            <div className="flex items-center justify-between p-3 border-b">
                <div className="flex items-center gap-2 min-w-0">
                    <span className="text-sm font-medium truncate" title={filePath}>
                        {fileName}
                    </span>
                    <span className="text-xs text-muted-foreground shrink-0">
                        {staged ? i18n.t('artifactsUi.stagedTag') : i18n.t('artifactsUi.unstagedTag')}
                    </span>
                    <div className="flex items-center gap-2 text-xs shrink-0">
                        <span className="text-green-500">+{parsedDiff.additions}</span>
                        <span className="text-red-500">-{parsedDiff.deletions}</span>
                    </div>
                </div>
                <Button variant="ghost" size="icon" className="size-6 shrink-0" onClick={onClose}>
                    <X className="size-4" />
                </Button>
            </div>

            <OverflowContainer className="flex-1 min-h-0">
                <div className="text-xs font-mono">
                    {parsedDiff.chunks.map((chunk, chunkIndex) => (
                        <div key={chunkIndex}>
                            {/* Chunk header */}
                            <div className="px-3 py-1 bg-blue-500/10 text-blue-400 sticky top-0">{chunk.header}</div>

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
            </OverflowContainer>
        </div>
    );
});
