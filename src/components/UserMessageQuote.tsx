import { memo, useState, useEffect, useMemo } from 'react';
import i18n from '@/lib/i18n';
import { FileCode, Quote } from 'lucide-react';
import { cn } from '@/lib/utils';
import { highlightCode } from '@/lib/shikiHighlighter';
import { useTheme } from '@/hooks';
import type { ParsedQuote } from '@/atoms/quote';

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

// Parse Shiki HTML output to extract line content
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
        const innerMatch = line.match(/<span class="line"[^>]*>([\s\S]*)<\/span>/);
        if (innerMatch) {
            lines.push(innerMatch[1]);
        } else {
            lines.push(line);
        }
    }

    return lines;
}

interface UserMessageQuoteProps {
    quote: ParsedQuote;
    className?: string;
}

export const UserMessageQuote = memo(function UserMessageQuote({ quote, className }: UserMessageQuoteProps) {
    const { effectiveTheme } = useTheme();
    const [highlightedLines, setHighlightedLines] = useState<string[]>([]);

    const language = useMemo(() => getLanguageFromPath(quote.filePath), [quote.filePath]);
    const lines = useMemo(() => quote.content.split('\n'), [quote.content]);

    // Syntax highlighting
    useEffect(() => {
        if (!quote.content) {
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
                setHighlightedLines(lines.map(line => line.replace(/</g, '&lt;').replace(/>/g, '&gt;')));
            });
    }, [quote.content, language, effectiveTheme, lines]);

    const isDark = effectiveTheme === 'dark';
    const bgColor = isDark ? 'color-mix(in srgb, var(--muted) 40%, transparent)' : 'color-mix(in srgb, var(--muted) 60%, transparent)';

    // Calculate line number width based on max line number
    const startLineNum = quote.startLine;
    const maxLineNum = startLineNum + lines.length - 1;
    const lineNumWidth = Math.max(3, String(maxLineNum).length + 1);

    // Line info display (e.g., "L10-15")
    const lineInfo = quote.startLine !== quote.endLine ? `L${quote.startLine}-${quote.endLine}` : `L${quote.startLine}`;

    return (
        <div className={cn('rounded-lg border border-border/40 overflow-hidden mb-2 whitespace-normal', className)} style={{ backgroundColor: bgColor }}>
            {/* Header */}
            <div className="flex items-center gap-2 px-3 py-1.5 border-b border-border/30 bg-black/5 dark:bg-white/5">
                <Quote className="size-3 text-primary/70" />
                <span className="text-[11px] font-medium text-foreground/70">{i18n.t('common.quote')}</span>
                <div className="flex items-center gap-1.5 ml-auto">
                    <FileCode className="size-3 text-muted-foreground/70" />
                    <span className="text-[10px] font-mono text-muted-foreground/70 truncate max-w-[250px]" title={quote.filePath}>
                        {quote.filePath}
                    </span>
                    <span className="text-[9px] font-mono text-muted-foreground/50 bg-muted/50 px-1 py-0.5 rounded">{lineInfo}</span>
                </div>
            </div>

            {/* Code content */}
            <div className="py-1">
                {lines.map((line, idx) => {
                    const lineNum = startLineNum + idx;
                    const hasHighlight = idx < highlightedLines.length && highlightedLines[idx];

                    return (
                        <div key={idx} className="flex font-mono text-[0.7rem] leading-[1.5]">
                            <span
                                className="flex-shrink-0 pr-3 pl-3 text-right text-muted-foreground/30 select-none"
                                style={{ minWidth: `${lineNumWidth + 1.5}ch`, backgroundColor: bgColor }}
                            >
                                {lineNum}
                            </span>
                            <span className="flex-1 pr-3 whitespace-pre overflow-hidden text-ellipsis">
                                {hasHighlight ? (
                                    <span dangerouslySetInnerHTML={{ __html: highlightedLines[idx] }} />
                                ) : (
                                    <span className="text-foreground/70">{line}</span>
                                )}
                            </span>
                        </div>
                    );
                })}
            </div>
        </div>
    );
});
