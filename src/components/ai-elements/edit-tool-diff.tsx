'use client';

import { cn } from '@/lib/utils';
import { useTheme } from '@/hooks/useTheme';
import { diffLines as computeDiffLines, type Change } from 'diff';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { ComponentProps, CSSProperties } from 'react';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { oneDark, oneLight } from 'react-syntax-highlighter/dist/esm/styles/prism';
import { useVirtualizer } from '@tanstack/react-virtual';

// Types for syntax highlighter renderer (defined locally since not exported from @types)
interface RendererNode {
    type: 'element' | 'text';
    value?: string | number;
    tagName?: string;
    properties?: { className: string[]; [key: string]: unknown };
    children?: RendererNode[];
}

interface RendererProps {
    rows: RendererNode[];
    stylesheet: Record<string, CSSProperties>;
    useInlineStyles: boolean;
}

export type EditToolDiffProps = ComponentProps<'div'> & {
    oldString: string;
    newString: string;
    filePath?: string;
    startLine?: number;
    maxVisibleLines?: number;
};

// Map file extensions to Prism language identifiers
const getLanguageFromPath = (filePath: string): string => {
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
};

type DiffLineType = 'added' | 'removed' | 'unchanged';

interface DiffLine {
    content: string;
    type: DiffLineType;
    prefix: string;
    lineNumber: number;
}

interface HighlightedLine {
    diffLine: DiffLine;
    tokens: Array<{ style: CSSProperties; content: string }>;
}

const LINE_HEIGHT = 18; // Approximate line height in pixels
const DEFAULT_MAX_VISIBLE_LINES = 20;

export const EditToolDiff = ({
    className,
    oldString,
    newString,
    filePath,
    startLine = 1,
    maxVisibleLines = DEFAULT_MAX_VISIBLE_LINES,
    ...props
}: EditToolDiffProps) => {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const language = useMemo(() => (filePath ? getLanguageFromPath(filePath) : 'text'), [filePath]);
    // Enable word wrap for markdown/text files where line breaks aren't semantically important
    const shouldWrap = language === 'markdown' || language === 'text';
    const scrollContainerRef = useRef<HTMLDivElement>(null);
    const userHasScrolledRef = useRef(false);

    const { lines, code, maxLineLength } = useMemo(() => {
        const diffResult = computeDiffLines(oldString, newString);
        const resultLines: DiffLine[] = [];

        let oldLineNum = startLine;
        let newLineNum = startLine;

        diffResult.forEach((change: Change) => {
            const changeLines = change.value.split('\n');
            if (changeLines[changeLines.length - 1] === '') {
                changeLines.pop();
            }

            changeLines.forEach(line => {
                if (change.added) {
                    resultLines.push({ content: line, type: 'added', prefix: '+', lineNumber: newLineNum });
                    newLineNum++;
                } else if (change.removed) {
                    resultLines.push({ content: line, type: 'removed', prefix: '-', lineNumber: oldLineNum });
                    oldLineNum++;
                } else {
                    resultLines.push({ content: line, type: 'unchanged', prefix: ' ', lineNumber: oldLineNum });
                    oldLineNum++;
                    newLineNum++;
                }
            });
        });

        const codeStr = resultLines.map(l => l.content).join('\n');
        // Calculate max line length for width estimation (approx 7.2px per char in text-xs monospace)
        const maxLineLength = Math.max(...resultLines.map(l => l.content.length), 0);
        return { lines: resultLines, code: codeStr, maxLineLength };
    }, [oldString, newString, startLine]);

    // Store highlighted tokens for each line
    const highlightedLinesRef = useRef<HighlightedLine[]>([]);
    const lastThemeRef = useRef<string>(effectiveTheme);
    const lastCodeRef = useRef<string>('');
    const [, forceUpdate] = useState(0);

    const rowVirtualizer = useVirtualizer({
        count: lines.length,
        getScrollElement: () => scrollContainerRef.current,
        estimateSize: () => LINE_HEIGHT,
        overscan: 5,
    });

    // Detect if user has manually scrolled away from bottom
    useEffect(() => {
        const scrollContainer = scrollContainerRef.current;
        if (!scrollContainer) return;

        const handleScroll = () => {
            const { scrollTop, scrollHeight, clientHeight } = scrollContainer;
            const isAtBottom = scrollHeight - scrollTop - clientHeight < 20; // 20px threshold
            // If user scrolls away from bottom, stop auto-scrolling
            // If user scrolls back to bottom, resume auto-scrolling
            userHasScrolledRef.current = !isAtBottom;
        };

        scrollContainer.addEventListener('scroll', handleScroll);
        return () => scrollContainer.removeEventListener('scroll', handleScroll);
    }, []);

    // Auto-scroll to bottom when content changes (during streaming)
    useEffect(() => {
        if (userHasScrolledRef.current || !scrollContainerRef.current || lines.length === 0) return;

        const scrollContainer = scrollContainerRef.current;
        // Use requestAnimationFrame to ensure DOM is ready
        requestAnimationFrame(() => {
            scrollContainer.scrollTop = scrollContainer.scrollHeight;
        });
    }, [lines.length]);

    const getLineBackground = (type: DiffLineType): string | undefined => {
        if (type === 'added') return 'rgba(34, 197, 94, 0.15)';
        if (type === 'removed') return 'rgba(239, 68, 68, 0.15)';
        return undefined;
    };

    const getLineNumberColor = (type: DiffLineType): string => {
        if (type === 'added') return 'text-green-600 dark:text-green-400';
        if (type === 'removed') return 'text-red-600 dark:text-red-400';
        return 'text-muted-foreground';
    };

    const maxHeight = maxVisibleLines * LINE_HEIGHT;

    // Helper to extract text content from a renderer node
    const extractNodeContent = (node: RendererNode): string => {
        if (node.type === 'text') {
            return String(node.value ?? '');
        }
        return node.children?.map(extractNodeContent).join('') || '';
    };

    // Custom renderer to capture highlighted tokens
    const captureTokens = () => {
        return ({ rows, stylesheet, useInlineStyles }: RendererProps) => {
            // Store highlighted lines
            const newHighlightedLines = rows.map((row: RendererNode, i: number) => {
                const tokens: Array<{ style: CSSProperties; content: string }> = [];
                row.children?.forEach((token: RendererNode) => {
                    if (token.type === 'text') {
                        tokens.push({ style: {}, content: String(token.value ?? '') });
                    } else {
                        const tokenStyle: CSSProperties = useInlineStyles
                            ? (token.properties?.className
                                  ?.map((c: string) => stylesheet[c])
                                  .reduce((acc: CSSProperties, s: CSSProperties) => ({ ...acc, ...s }), {}) ?? {})
                            : {};
                        const content = extractNodeContent(token);
                        tokens.push({ style: tokenStyle, content });
                    }
                });
                return {
                    diffLine: lines[i],
                    tokens,
                };
            });
            // Update if length, theme, or content changed to support streaming updates
            const themeChanged = lastThemeRef.current !== effectiveTheme;
            const contentChanged = lastCodeRef.current !== code;
            if (highlightedLinesRef.current.length !== newHighlightedLines.length || themeChanged || contentChanged) {
                highlightedLinesRef.current = newHighlightedLines;
                lastThemeRef.current = effectiveTheme;
                lastCodeRef.current = code;
                forceUpdate(n => n + 1);
            }
            // Return null as we'll render using virtualizer
            return null;
        };
    };

    // Non-virtualized rendering for markdown/text files that support word wrap
    const renderWrappedLines = () => {
        if (highlightedLinesRef.current.length === 0) return null;

        return (
            <div>
                {highlightedLinesRef.current.map((highlightedLine, index) => {
                    const { diffLine, tokens } = highlightedLine;

                    return (
                        <div key={index} style={{ backgroundColor: getLineBackground(diffLine.type) }} className="flex min-w-full">
                            <span className="sticky left-0 z-10 flex-shrink-0 bg-muted">
                                <span
                                    className={cn('select-none min-w-[3.5rem] block text-right pr-2', getLineNumberColor(diffLine.type))}
                                    style={{ backgroundColor: getLineBackground(diffLine.type) }}
                                >
                                    {diffLine.lineNumber}
                                    <span className="ml-1">{diffLine.prefix}</span>
                                </span>
                            </span>
                            <span className="flex-1 whitespace-pre-wrap break-words">
                                {tokens.map((token, j) => (
                                    <span key={j} style={token.style}>
                                        {token.content}
                                    </span>
                                ))}
                            </span>
                        </div>
                    );
                })}
            </div>
        );
    };

    const renderVirtualizedLines = () => {
        if (highlightedLinesRef.current.length === 0) return null;

        // Estimate content width: line numbers (~56px) + content (chars * ~7.2px for text-xs monospace) + buffer
        const estimatedContentWidth = 56 + maxLineLength * 7.2 + 10;

        return (
            <div
                style={{
                    height: `${rowVirtualizer.getTotalSize()}px`,
                    minWidth: `max(100%, ${estimatedContentWidth}px)`,
                    position: 'relative',
                }}
            >
                {rowVirtualizer.getVirtualItems().map(virtualItem => {
                    const highlightedLine = highlightedLinesRef.current[virtualItem.index];
                    if (!highlightedLine) return null;

                    const { diffLine, tokens } = highlightedLine;

                    return (
                        <div
                            key={virtualItem.key}
                            style={{
                                position: 'absolute',
                                top: 0,
                                left: 0,
                                height: `${virtualItem.size}px`,
                                transform: `translateY(${virtualItem.start}px)`,
                            }}
                            className="w-full"
                        >
                            <div style={{ backgroundColor: getLineBackground(diffLine.type) }} className="flex min-w-full h-full">
                                <span className="sticky left-0 z-10 flex-shrink-0 bg-muted">
                                    <span
                                        className={cn('select-none min-w-[3.5rem] block text-right pr-2 h-full', getLineNumberColor(diffLine.type))}
                                        style={{ backgroundColor: getLineBackground(diffLine.type) }}
                                    >
                                        {diffLine.lineNumber}
                                        <span className="ml-1">{diffLine.prefix}</span>
                                    </span>
                                </span>
                                <span className="flex-1 whitespace-pre">
                                    {tokens.map((token, j) => (
                                        <span key={j} style={token.style}>
                                            {token.content}
                                        </span>
                                    ))}
                                </span>
                            </div>
                        </div>
                    );
                })}
            </div>
        );
    };

    return (
        <div className={cn('rounded-md border border-border/60 bg-muted/40 overflow-hidden', className)} {...props}>
            {filePath && <div className="px-3 py-1.5 bg-muted/60 border-b border-border/60 text-xs text-muted-foreground font-mono truncate">{filePath}</div>}
            {/* Hidden syntax highlighter to capture tokens */}
            <div className="hidden">
                {/* eslint-disable-next-line @typescript-eslint/no-explicit-any */}
                <SyntaxHighlighter language={language} style={isDark ? oneDark : oneLight} renderer={captureTokens() as any}>
                    {code}
                </SyntaxHighlighter>
            </div>
            {/* Scrollable container - virtualized for code, non-virtualized for markdown/text */}
            <div ref={scrollContainerRef} className="overflow-auto font-mono text-xs leading-[18px]" style={{ maxHeight: `${maxHeight}px` }}>
                {shouldWrap ? renderWrappedLines() : renderVirtualizedLines()}
            </div>
        </div>
    );
};
