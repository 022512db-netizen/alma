import { memo, useMemo, useState, useEffect } from 'react';
import { Loader2, FileCode, PenLine } from 'lucide-react';
import { codeToHtml } from 'shiki';
import { useTheme } from '@/hooks';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { cn } from '@/lib/utils';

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
    const displayContent = streamingFile ? streamingFile.content : selectedFileContent;
    const displayLanguage = streamingFile ? getLanguageFromPath(streamingFile.filePath) : selectedFileLanguage || 'plaintext';
    const isStreaming = streamingFile?.isStreaming ?? false;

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

            {/* Code content - use plain pre during streaming for performance */}
            <div className="flex-1 overflow-auto">
                {isStreaming ? (
                    // During streaming, use plain pre tag to avoid expensive syntax highlighting on every update
                    <div className="p-4">
                        <pre className="font-mono text-[0.8125rem] whitespace-pre">{displayContent || ''}</pre>
                        <span className="inline-block w-2 h-4 bg-primary animate-pulse rounded-sm" />
                    </div>
                ) : (
                    // After streaming completes, use syntax highlighting
                    <ShikiHighlighter content={displayContent || ''} language={displayLanguage} isDark={isDark} />
                )}
            </div>
        </div>
    );
});

// Shiki-based syntax highlighter for better performance
interface ShikiHighlighterProps {
    content: string;
    language: string;
    isDark: boolean;
}

const ShikiHighlighter = memo(
    function ShikiHighlighter({ content, language, isDark }: ShikiHighlighterProps) {
        const [html, setHtml] = useState<string>('');
        const [isLoading, setIsLoading] = useState(true);

        useEffect(() => {
            let cancelled = false;
            setIsLoading(true);

            codeToHtml(content, {
                lang: language,
                theme: isDark ? 'one-dark-pro' : 'one-light',
            })
                .then(result => {
                    if (!cancelled) {
                        setHtml(result);
                        setIsLoading(false);
                    }
                })
                .catch(() => {
                    if (!cancelled) {
                        // Fallback to plain text on error
                        setHtml(`<pre><code>${content.replace(/</g, '&lt;').replace(/>/g, '&gt;')}</code></pre>`);
                        setIsLoading(false);
                    }
                });

            return () => {
                cancelled = true;
            };
        }, [content, language, isDark]);

        if (isLoading) {
            // Show plain text while loading to avoid layout shift
            return (
                <div className="p-4">
                    <pre className="font-mono text-[0.8125rem]">{content}</pre>
                </div>
            );
        }

        return (
            <>
                <style>{`
                    .shiki-line-numbers code {
                        counter-reset: line;
                        display: grid;
                    }
                    .shiki-line-numbers .line {
                        display: block;
                        line-height: 1.5;
                        white-space: pre;
                    }
                    .shiki-line-numbers .line::before {
                        counter-increment: line;
                        content: counter(line);
                        display: inline-block;
                        width: 2.5rem;
                        padding-right: 1rem;
                        margin-right: 0.5rem;
                        text-align: right;
                        color: hsl(var(--muted-foreground) / 0.5);
                        user-select: none;
                    }
                `}</style>
                <div
                    className="shiki-line-numbers p-4 overflow-x-auto [&_pre]:!bg-transparent [&_pre]:!m-0 [&_pre]:!p-0 [&_code]:font-mono [&_code]:text-[0.8125rem]"
                    dangerouslySetInnerHTML={{ __html: html }}
                />
            </>
        );
    },
    (prevProps, nextProps) => {
        return prevProps.content === nextProps.content && prevProps.language === nextProps.language && prevProps.isDark === nextProps.isDark;
    }
);
