import { memo, useCallback, useState, useEffect, useMemo } from 'react';
import i18n from '@/lib/i18n';
import { useAtom } from 'jotai';
import { X, FileCode, Quote } from 'lucide-react';
import { fileQuoteAtom } from '@/atoms/quote';
import { cn } from '@/lib/utils';
import { highlightCode } from '@/lib/shikiHighlighter';
import { useTheme } from '@/hooks';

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

// Parse Shiki HTML output to extract line content (without the outer span.line wrapper)
function parseShikiLineContents(html: string): string[] {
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
        const line = codeContent.slice(start, end).trim();
        // Remove the outer <span class="line">...</span> wrapper, keep inner content
        const innerMatch = line.match(/<span class="line"[^>]*>([\s\S]*)<\/span>/);
        if (innerMatch) {
            lines.push(innerMatch[1]);
        } else {
            lines.push(line);
        }
    }

    return lines;
}

interface QuoteDisplayProps {
    className?: string;
}

export const QuoteDisplay = memo(function QuoteDisplay({ className }: QuoteDisplayProps) {
    const [quote, setQuote] = useAtom(fileQuoteAtom);
    const { effectiveTheme } = useTheme();
    const [highlightedLines, setHighlightedLines] = useState<string[]>([]);

    const handleClear = useCallback(() => {
        setQuote(null);
    }, [setQuote]);

    const language = useMemo(() => (quote ? getLanguageFromPath(quote.filePath) : 'plaintext'), [quote]);

    const lines = useMemo(() => quote?.content.split('\n') || [], [quote?.content]);

    // Syntax highlighting
    useEffect(() => {
        if (!quote?.content) {
            setHighlightedLines([]);
            return;
        }

        const isDark = effectiveTheme === 'dark';
        highlightCode(quote.content, language, isDark)
            .then(result => {
                const parsed = parseShikiLineContents(result);
                setHighlightedLines(parsed);
            })
            .catch(() => {
                // Fallback to escaped plain text
                setHighlightedLines(lines.map(line => line.replace(/</g, '&lt;').replace(/>/g, '&gt;')));
            });
    }, [quote?.content, language, effectiveTheme, lines]);

    if (!quote) return null;

    // Display relative path (the filePath is already relative in most cases)
    const displayPath = quote.filePath;
    const lineInfo =
        quote.startLine !== undefined && quote.endLine !== undefined
            ? `L${quote.startLine}-${quote.endLine}`
            : quote.startLine !== undefined
              ? `L${quote.startLine}`
              : null;

    const startLineNum = quote.startLine ?? 1;
    const maxPreviewLines = 4;
    const hasMore = lines.length > maxPreviewLines;
    const displayLines = lines.slice(0, maxPreviewLines);
    const displayHighlightedLines = highlightedLines.slice(0, maxPreviewLines);

    const isDark = effectiveTheme === 'dark';
    const bgColor = isDark ? 'color-mix(in srgb, var(--muted) 30%, var(--background))' : 'color-mix(in srgb, var(--muted) 80%, var(--background))';

    // Calculate line number width based on max line number
    const maxLineNum = startLineNum + displayLines.length - 1;
    const lineNumWidth = Math.max(3, String(maxLineNum).length + 1);

    return (
        <div
            className={cn(
                'group relative mb-2 rounded-lg border border-border/60 overflow-hidden',
                'animate-in slide-in-from-bottom-2 fade-in duration-200',
                className
            )}
            style={{ backgroundColor: bgColor }}
        >
            {/* Header */}
            <div className="flex items-center gap-2 px-3 py-1.5 border-b border-border/40 bg-muted/20">
                <Quote className="size-3.5 text-primary/70" />
                <span className="text-xs font-medium text-foreground/80">{i18n.t('common.quote')}</span>
                <div className="flex items-center gap-1.5 ml-auto">
                    <FileCode className="size-3 text-muted-foreground" />
                    <span className="text-[11px] font-mono text-muted-foreground truncate max-w-[300px]" title={displayPath}>
                        {displayPath}
                    </span>
                    {lineInfo && <span className="text-[10px] font-mono text-muted-foreground/60 bg-muted/50 px-1.5 py-0.5 rounded">{lineInfo}</span>}
                </div>
                <button
                    type="button"
                    onClick={handleClear}
                    className="ml-2 p-0.5 rounded hover:bg-destructive/10 text-muted-foreground hover:text-destructive transition-colors"
                    aria-label={i18n.t('common.removeQuote')}
                >
                    <X className="size-3.5" />
                </button>
            </div>

            {/* Code content with line numbers */}
            <div className="py-1">
                {displayLines.map((line, idx) => {
                    const lineNum = startLineNum + idx;
                    const hasHighlight = idx < displayHighlightedLines.length && displayHighlightedLines[idx];

                    return (
                        <div key={idx} className="flex font-mono text-[0.75rem] leading-[1.6]">
                            <span
                                className="flex-shrink-0 pr-3 pl-3 text-right text-muted-foreground/40 select-none"
                                style={{ minWidth: `${lineNumWidth + 1.5}ch`, backgroundColor: bgColor }}
                            >
                                {lineNum}
                            </span>
                            <span className="flex-1 pr-3 whitespace-pre overflow-hidden text-ellipsis">
                                {hasHighlight ? (
                                    <span dangerouslySetInnerHTML={{ __html: displayHighlightedLines[idx] }} />
                                ) : (
                                    <span className="text-foreground/70">{line}</span>
                                )}
                            </span>
                        </div>
                    );
                })}
                {hasMore && (
                    <div className="flex font-mono text-[0.75rem] leading-[1.6]">
                        <span
                            className="flex-shrink-0 pr-3 pl-3 text-right select-none"
                            style={{ minWidth: `${lineNumWidth + 1.5}ch`, backgroundColor: bgColor }}
                        />
                        <span className="flex-1 pr-3 text-muted-foreground/50 italic">... +{lines.length - maxPreviewLines} more lines</span>
                    </div>
                )}
            </div>
        </div>
    );
});
