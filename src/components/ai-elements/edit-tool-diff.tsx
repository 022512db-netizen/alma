'use client';

import { cn } from '@/lib/utils';
import { useTheme } from '@/hooks/useTheme';
import { highlightCode } from '@/lib/shikiHighlighter';
import { diffLines as computeDiffLines, type Change } from 'diff';
import { memo, useEffect, useMemo, useRef, useState, useCallback } from 'react';
import type { ComponentProps } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';

export type EditToolDiffProps = ComponentProps<'div'> & {
    oldString: string;
    newString: string;
    filePath?: string;
    startLine?: number;
    maxVisibleLines?: number;
};

// Map file extensions to language identifiers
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
        lines.push(line);
    }

    return lines;
}

const LINE_HEIGHT = 18;
const DEFAULT_MAX_VISIBLE_LINES = 20;
const HIGHLIGHT_THROTTLE_MS = 300;

/**
 * Coalesce a rapidly-changing (oldString, newString) pair down to the display
 * refresh rate. During tool-argument streaming, `new_string` grows one token at
 * a time and the parent re-renders on every token — which can be far more often
 * than 60fps. Feeding every intermediate value straight into the diff pipeline
 * means recomputing the Myers diff and reconciling the virtualized rows once per
 * token, which is what makes streaming feel janky.
 *
 * Instead we sample the latest pair at most once per animation frame. The
 * component still re-renders per token (props change), but that render is cheap:
 * the expensive `useMemo(diff)`, highlight, and auto-scroll all key off the
 * coalesced values, so they run at frame rate. The trailing value always lands
 * (a frame is scheduled whenever the displayed pair lags the latest), so the
 * final, complete diff is never dropped.
 */
function useFrameCoalescedStrings(oldString: string, newString: string): [string, string] {
    const [displayed, setDisplayed] = useState<[string, string]>(() => [oldString, newString]);
    const latestRef = useRef<[string, string]>(displayed);
    latestRef.current = [oldString, newString];
    const rafRef = useRef<number | null>(null);

    useEffect(() => {
        // Already showing the freshest values — nothing to schedule.
        if (displayed[0] === oldString && displayed[1] === newString) return;
        // A frame is already pending; it will commit whatever is latest.
        if (rafRef.current != null) return;
        rafRef.current = requestAnimationFrame(() => {
            rafRef.current = null;
            setDisplayed(latestRef.current);
        });
    }, [oldString, newString, displayed]);

    useEffect(
        () => () => {
            if (rafRef.current != null) cancelAnimationFrame(rafRef.current);
        },
        []
    );

    return displayed;
}

const EditToolDiffImpl = ({
    className,
    oldString,
    newString,
    filePath,
    startLine = 1,
    maxVisibleLines = DEFAULT_MAX_VISIBLE_LINES,
    ...props
}: EditToolDiffProps) => {
    // Coalesce fast streaming updates to the frame rate so the diff/highlight
    // pipeline below runs at ≤60fps instead of once per streamed token.
    const [oldStr, newStr] = useFrameCoalescedStrings(oldString, newString);

    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const language = useMemo(() => (filePath ? getLanguageFromPath(filePath) : 'text'), [filePath]);
    const shouldWrap = language === 'markdown' || language === 'text';
    const scrollContainerRef = useRef<HTMLDivElement>(null);
    const userHasScrolledRef = useRef(false);
    const lastHighlightTimeRef = useRef(0);
    const pendingHighlightRef = useRef<ReturnType<typeof setTimeout> | null>(null);

    const [highlightedLines, setHighlightedLines] = useState<string[]>([]);
    const [highlightedContent, setHighlightedContent] = useState<string>('');

    const { lines, code, maxLineLength } = useMemo(() => {
        const diffResult = computeDiffLines(oldStr, newStr);
        const resultLines: DiffLine[] = [];

        let oldLineNum = startLine;
        let newLineNum = startLine;
        let maxLen = 0;

        diffResult.forEach((change: Change) => {
            const changeLines = change.value.split('\n');
            if (changeLines[changeLines.length - 1] === '') {
                changeLines.pop();
            }

            changeLines.forEach(line => {
                if (line.length > maxLen) maxLen = line.length;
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
        return { lines: resultLines, code: codeStr, maxLineLength: maxLen };
    }, [oldStr, newStr, startLine]);

    const runHighlight = useCallback(
        (contentToHighlight: string) => {
            highlightCode(contentToHighlight, language, isDark)
                .then(result => {
                    const parsedLines = parseShikiLines(result);
                    setHighlightedLines(parsedLines);
                    setHighlightedContent(contentToHighlight);
                })
                .catch(() => {
                    const plainLines = contentToHighlight
                        .split('\n')
                        .map(line => `<span class="line">${line.replace(/</g, '&lt;').replace(/>/g, '&gt;')}</span>`);
                    setHighlightedLines(plainLines);
                    setHighlightedContent(contentToHighlight);
                });
        },
        [language, isDark]
    );

    // Run syntax highlighting with throttling for streaming
    useEffect(() => {
        if (!code) {
            setHighlightedLines([]);
            return;
        }

        // Skip if content hasn't changed
        if (highlightedContent === code) {
            return;
        }

        const now = Date.now();
        const timeSinceLastHighlight = now - lastHighlightTimeRef.current;

        if (timeSinceLastHighlight >= HIGHLIGHT_THROTTLE_MS) {
            lastHighlightTimeRef.current = now;
            runHighlight(code);
        } else {
            // Schedule a highlight for later
            if (pendingHighlightRef.current) {
                clearTimeout(pendingHighlightRef.current);
            }
            pendingHighlightRef.current = setTimeout(() => {
                lastHighlightTimeRef.current = Date.now();
                runHighlight(code);
                pendingHighlightRef.current = null;
            }, HIGHLIGHT_THROTTLE_MS - timeSinceLastHighlight);
        }

        return () => {
            if (pendingHighlightRef.current) {
                clearTimeout(pendingHighlightRef.current);
            }
        };
    }, [code, highlightedContent, runHighlight]);

    // Re-highlight when theme changes
    useEffect(() => {
        if (code) {
            lastHighlightTimeRef.current = Date.now();
            runHighlight(code);
        }
    }, [isDark]); // eslint-disable-line react-hooks/exhaustive-deps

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
            const isAtBottom = scrollHeight - scrollTop - clientHeight < 20;
            userHasScrolledRef.current = !isAtBottom;
        };

        scrollContainer.addEventListener('scroll', handleScroll);
        return () => scrollContainer.removeEventListener('scroll', handleScroll);
    }, []);

    // Auto-scroll to bottom when content changes (during streaming)
    useEffect(() => {
        if (userHasScrolledRef.current || !scrollContainerRef.current || lines.length === 0) return;

        const scrollContainer = scrollContainerRef.current;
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
    // Check if highlighted content is a valid prefix of current code (for streaming)
    // or exactly matches (for static content)
    const isHighlightValid =
        highlightedLines.length > 0 && (highlightedContent === code || code.startsWith(highlightedContent.slice(0, Math.min(100, highlightedContent.length))));

    const renderWrappedLines = () => {
        if (lines.length === 0) return null;

        return (
            <div>
                {lines.map((diffLine, index) => {
                    const hasHighlight = isHighlightValid && index < highlightedLines.length;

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
                                {hasHighlight ? <span dangerouslySetInnerHTML={{ __html: highlightedLines[index] || '' }} /> : <span>{diffLine.content}</span>}
                            </span>
                        </div>
                    );
                })}
            </div>
        );
    };

    const renderVirtualizedLines = () => {
        if (lines.length === 0) return null;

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
                    const diffLine = lines[virtualItem.index];
                    if (!diffLine) return null;

                    const hasHighlight = isHighlightValid && virtualItem.index < highlightedLines.length;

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
                                    {hasHighlight ? (
                                        <span dangerouslySetInnerHTML={{ __html: highlightedLines[virtualItem.index] || '' }} />
                                    ) : (
                                        <span>{diffLine.content}</span>
                                    )}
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
            <div ref={scrollContainerRef} className="overflow-auto font-mono text-xs leading-[18px]" style={{ maxHeight: `${maxHeight}px` }}>
                {shouldWrap ? renderWrappedLines() : renderVirtualizedLines()}
            </div>
        </div>
    );
};

// Memoized so an unrelated parent re-render (e.g. another tool streaming in the
// same message) doesn't re-run the diff pipeline when this tool's args are
// unchanged. During streaming the string props change every token, so this
// intentionally doesn't bail then — the frame coalescing above is what bounds
// the per-token work.
export const EditToolDiff = memo(EditToolDiffImpl);
