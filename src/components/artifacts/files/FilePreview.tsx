import { memo, useMemo, useState, useEffect, useDeferredValue, useRef } from 'react';
import { Loader2, FileCode, PenLine } from 'lucide-react';
import { codeToHtml } from 'shiki';
import { useTheme } from '@/hooks';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { cn } from '@/lib/utils';
import { useVirtualizer } from '@tanstack/react-virtual';

// Helper to detect language from file extension
function getLanguageFromPath(filePath: string): string {
    const ext = filePath.split('.').pop()?.toLowerCase() || '';
    const langMap: Record<string, string> = {
        ts: 'typescript',
        tsx: 'tsx',
        js: 'javascript',
        jsx: 'jsx',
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
        less: 'less',
        json: 'json',
        yaml: 'yaml',
        yml: 'yaml',
        md: 'markdown',
        sql: 'sql',
        sh: 'bash',
        bash: 'bash',
        zsh: 'bash',
        xml: 'xml',
        toml: 'toml',
        ini: 'ini',
        vue: 'vue',
        svelte: 'svelte',
    };
    return langMap[ext] || 'plaintext';
}

export const FilePreview = memo(function FilePreview() {
    const { selectedFilePath, selectedFileContent, selectedFileLanguage, isLoadingFileContent, streamingFiles, workspacePath } = useArtifactWorkspaceContext();
    const { theme } = useTheme();

    // Check if the selected file is a streaming file
    const streamingFile = useMemo(() => {
        if (!selectedFilePath) return null;
        return streamingFiles.find(sf => {
            // Check both absolute and relative paths
            if (sf.filePath === selectedFilePath) return true;
            if (workspacePath && sf.filePath.startsWith(workspacePath)) {
                const relativePath = sf.filePath.slice(workspacePath.length).replace(/^\//, '');
                return relativePath === selectedFilePath;
            }
            return false;
        });
    }, [selectedFilePath, streamingFiles, workspacePath]);

    // Determine the content and language to display
    const rawContent = streamingFile ? streamingFile.content : selectedFileContent;
    const displayLanguage = streamingFile ? getLanguageFromPath(streamingFile.filePath) : selectedFileLanguage || 'plaintext';
    const isStreaming = streamingFile?.isStreaming ?? false;

    // Use deferred value for content ONLY when not streaming
    // During streaming, we need immediate content updates to show progress
    // Using deferred value during streaming causes isStreaming and content to become out of sync,
    // which leads to flickering between highlighted and plain text states
    const deferredContent = useDeferredValue(rawContent);
    const displayContent = isStreaming ? rawContent : deferredContent;

    if (isLoadingFileContent && !streamingFile) {
        return (
            <div className="h-full flex items-center justify-center">
                <Loader2 className="size-6 animate-spin text-muted-foreground" />
            </div>
        );
    }

    if (!displayContent && !streamingFile) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground">
                <FileCode className="size-12 mb-2 opacity-50" />
                <p className="text-sm">No content to display</p>
            </div>
        );
    }

    const isDark = theme === 'dark';

    return (
        <div className="h-full flex flex-col">
            {/* File path header */}
            <div className={cn('px-3 py-1.5 border-b border-border bg-muted/30 flex items-center gap-2', isStreaming && 'bg-primary/5')}>
                <span className="text-xs font-mono text-muted-foreground flex-1 truncate">{selectedFilePath}</span>
                {isStreaming && (
                    <span className="flex items-center gap-1 text-[10px] text-primary">
                        <PenLine className="size-3 animate-pulse" />
                        Writing...
                    </span>
                )}
            </div>

            {/* Code content */}
            <div className="flex-1 overflow-auto">
                <ShikiHighlighter content={displayContent || ''} language={displayLanguage} isDark={isDark} isStreaming={isStreaming} />
            </div>
        </div>
    );
});

// Plain text renderer for streaming content - avoids expensive syntax highlighting
// Uses a simple pre tag without line-by-line DOM elements for better performance
interface PlainTextRendererProps {
    content: string;
}

const PlainTextRenderer = memo(function PlainTextRenderer({ content }: PlainTextRendererProps) {
    return (
        <>
            <div className="p-4 overflow-x-auto">
                <pre className="!bg-transparent !m-0 !p-0 font-mono text-[0.8125rem] whitespace-pre leading-[1.5]">{content}</pre>
            </div>
            <div className="px-4 pb-2">
                <span className="inline-block w-2 h-4 bg-primary animate-pulse rounded-sm" />
            </div>
        </>
    );
});

// Shiki-based syntax highlighter with virtual scrolling for better performance
interface ShikiHighlighterProps {
    content: string;
    language: string;
    isDark: boolean;
    isStreaming?: boolean;
}

const LINE_HEIGHT = 19.5; // line-height: 1.5 * font-size: 13px

// Parse Shiki HTML output to extract individual line HTML
function parseShikiLines(html: string): string[] {
    // Extract the content inside <code>...</code>
    const codeMatch = html.match(/<code[^>]*>([\s\S]*?)<\/code>/);
    if (!codeMatch) return [];

    const codeContent = codeMatch[1];
    // Split by line spans - Shiki wraps each line in <span class="line">...</span>
    const lineRegex = /<span class="line"[^>]*>[\s\S]*?<\/span>/g;
    const lines = codeContent.match(lineRegex) || [];

    return lines;
}

const ShikiHighlighter = memo(
    function ShikiHighlighter({ content, language, isDark, isStreaming }: ShikiHighlighterProps) {
        const [lines, setLines] = useState<string[]>([]);
        const scrollContainerRef = useRef<HTMLDivElement>(null);
        // Track content from when streaming ended to trigger highlight
        const [contentToHighlight, setContentToHighlight] = useState<string>('');

        // When streaming ends, capture the content to highlight
        useEffect(() => {
            if (!isStreaming && content) {
                setContentToHighlight(content);
            }
        }, [isStreaming, content]);

        // Only run syntax highlighting when not streaming
        useEffect(() => {
            if (isStreaming || !contentToHighlight) {
                return;
            }

            let cancelled = false;

            codeToHtml(contentToHighlight, {
                lang: language,
                theme: isDark ? 'one-dark-pro' : 'one-light',
            })
                .then(result => {
                    if (!cancelled) {
                        const parsedLines = parseShikiLines(result);
                        setLines(parsedLines);
                    }
                })
                .catch(() => {
                    if (!cancelled) {
                        // Fallback to plain text on error
                        const plainLines = contentToHighlight
                            .split('\n')
                            .map(line => `<span class="line">${line.replace(/</g, '&lt;').replace(/>/g, '&gt;')}</span>`);
                        setLines(plainLines);
                    }
                });

            return () => {
                cancelled = true;
            };
        }, [contentToHighlight, language, isDark, isStreaming]);

        const rowVirtualizer = useVirtualizer({
            count: lines.length,
            getScrollElement: () => scrollContainerRef.current,
            estimateSize: () => LINE_HEIGHT,
            overscan: 10,
        });

        // During streaming, use plain text renderer for performance
        if (isStreaming) {
            return <PlainTextRenderer content={content} />;
        }

        if (lines.length === 0) {
            // Show plain text while waiting for syntax highlighting to complete
            return (
                <div className="p-4 overflow-x-auto">
                    <pre className="!bg-transparent !m-0 !p-0 font-mono text-[0.8125rem] whitespace-pre">{content}</pre>
                </div>
            );
        }

        return (
            <>
                <style>{`
                    .shiki-virtual-line {
                        display: flex;
                        line-height: 1.5;
                        white-space: pre;
                        font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", "Courier New", monospace;
                        font-size: 0.8125rem;
                    }
                    .shiki-virtual-line .line-number {
                        width: 2.5rem;
                        padding-right: 1rem;
                        margin-right: 0.5rem;
                        text-align: right;
                        color: hsl(var(--muted-foreground) / 0.5);
                        user-select: none;
                        flex-shrink: 0;
                    }
                    .shiki-virtual-line .line-content {
                        flex: 1;
                    }
                `}</style>
                <div ref={scrollContainerRef} className="h-full overflow-auto p-4">
                    <div
                        style={{
                            height: `${rowVirtualizer.getTotalSize()}px`,
                            width: '100%',
                            position: 'relative',
                        }}
                    >
                        {rowVirtualizer.getVirtualItems().map(virtualItem => (
                            <div
                                key={virtualItem.key}
                                className="shiki-virtual-line absolute left-0 w-full"
                                style={{
                                    height: `${virtualItem.size}px`,
                                    transform: `translateY(${virtualItem.start}px)`,
                                }}
                            >
                                <span className="line-number">{virtualItem.index + 1}</span>
                                <span className="line-content" dangerouslySetInnerHTML={{ __html: lines[virtualItem.index] || '' }} />
                            </div>
                        ))}
                    </div>
                </div>
            </>
        );
    },
    (prevProps, nextProps) => {
        // During streaming, only compare isStreaming flag to avoid expensive re-renders
        if (prevProps.isStreaming && nextProps.isStreaming) {
            return prevProps.content === nextProps.content;
        }
        return (
            prevProps.content === nextProps.content &&
            prevProps.language === nextProps.language &&
            prevProps.isDark === nextProps.isDark &&
            prevProps.isStreaming === nextProps.isStreaming
        );
    }
);
