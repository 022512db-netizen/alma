import { memo, useMemo, useState, useEffect } from 'react';
import { Loader2, FileCode, PenLine } from 'lucide-react';
import { codeToHtml } from 'shiki';
import { useTheme } from '@/hooks';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { ScrollArea } from '@/components/ui/scroll-area';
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
            <ScrollArea className="flex-1">
                {isStreaming ? (
                    // During streaming, use plain pre tag to avoid expensive syntax highlighting on every update
                    <div className="p-4">
                        <pre className="font-mono text-[0.8125rem] whitespace-pre-wrap break-words">{displayContent || ''}</pre>
                        <span className="inline-block w-2 h-4 bg-primary animate-pulse rounded-sm" />
                    </div>
                ) : (
                    // After streaming completes, use syntax highlighting
                    <ShikiHighlighter content={displayContent || ''} language={displayLanguage} isDark={isDark} />
                )}
            </ScrollArea>
        </div>
    );
});

// Shiki-based syntax highlighter for better performance
interface ShikiHighlighterProps {
    content: string;
    language: string;
    isDark: boolean;
}

// Add line numbers to shiki output by wrapping each line
function addLineNumbers(html: string): string {
    // Shiki wraps each line in <span class="line">...</span>
    // We add line number spans before each line
    let lineNum = 0;
    return html.replace(/<span class="line">/g, () => {
        lineNum++;
        return `<span class="line"><span class="line-number">${lineNum}</span>`;
    });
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
                        setHtml(addLineNumbers(result));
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
                    <pre className="font-mono text-[0.8125rem] whitespace-pre-wrap break-words">{content}</pre>
                </div>
            );
        }

        return (
            <div
                className={cn(
                    'shiki-wrapper p-4',
                    '[&_pre]:!bg-transparent [&_pre]:!m-0 [&_pre]:!p-0',
                    '[&_code]:font-mono [&_code]:text-[0.8125rem] [&_code]:leading-5',
                    '[&_pre]:whitespace-pre-wrap [&_pre]:break-words',
                    // Line styles - remove any margin/padding between lines
                    '[&_.line]:flex [&_.line]:leading-5 [&_.line]:m-0 [&_.line]:p-0 [&_.line]:min-h-0',
                    // Line numbers styles
                    '[&_.line-number]:select-none [&_.line-number]:text-muted-foreground/50 [&_.line-number]:pr-4 [&_.line-number]:text-right [&_.line-number]:min-w-[2.5rem] [&_.line-number]:inline-block'
                )}
                dangerouslySetInnerHTML={{ __html: html }}
            />
        );
    },
    (prevProps, nextProps) => {
        return prevProps.content === nextProps.content && prevProps.language === nextProps.language && prevProps.isDark === nextProps.isDark;
    }
);
