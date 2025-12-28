import { memo, useEffect, useRef, useState, useCallback, useMemo } from 'react';
import type { Artifact } from '@/types/artifact';
import { getDisplayLanguage } from '@/lib/artifactParser';
import { highlightCode } from '@/lib/shikiHighlighter';
import { ScrollArea, ScrollBar } from '@/components/ui/scroll-area';
import { useTheme } from '@/hooks';

interface CodeRendererProps {
    artifact: Artifact;
}

// Parse Shiki HTML output to extract individual line HTML
function parseShikiLines(html: string): string[] {
    // Extract the content inside <code>...</code>
    const codeMatch = html.match(/<code[^>]*>([\s\S]*?)<\/code>/);
    if (!codeMatch) return [];

    const codeContent = codeMatch[1];

    // Find all line span start positions
    const lineStartRegex = /<span class="line"[^>]*>/g;
    let match;
    const starts: number[] = [];

    while ((match = lineStartRegex.exec(codeContent)) !== null) {
        starts.push(match.index);
    }

    // Extract each line by slicing between start positions
    const lines: string[] = [];
    for (let i = 0; i < starts.length; i++) {
        const start = starts[i];
        const end = i + 1 < starts.length ? starts[i + 1] : codeContent.length;
        let line = codeContent.slice(start, end).trim();
        // Ensure the line ends with </span> (trim any trailing whitespace/newlines)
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

const HIGHLIGHT_THROTTLE_MS = 300;

export const CodeRenderer = memo(function CodeRenderer({ artifact }: CodeRendererProps) {
    const renderStart = performance.now();
    const language = getDisplayLanguage(artifact);
    const { effectiveTheme } = useTheme();
    const scrollContainerRef = useRef<HTMLDivElement>(null);
    const prevContentLengthRef = useRef<number>(0);
    const userHasScrolledRef = useRef(false);
    const lastHighlightTimeRef = useRef(0);
    const pendingHighlightRef = useRef<ReturnType<typeof setTimeout> | null>(null);

    const [highlightedLines, setHighlightedLines] = useState<string[]>([]);
    const [highlightedContent, setHighlightedContent] = useState<string>('');

    const isDark = effectiveTheme === 'dark';
    const rawLines = useMemo(() => artifact.content.split('\n'), [artifact.content]);

    const isHighlightValid = artifact.isStreaming
        ? highlightedContent.length > 0 && artifact.content.startsWith(highlightedContent.slice(0, Math.min(100, highlightedContent.length)))
        : highlightedContent === artifact.content;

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

    // Run syntax highlighting
    useEffect(() => {
        if (!artifact.content) {
            setHighlightedLines([]);
            return;
        }

        if (artifact.isStreaming) {
            // Throttle highlighting during streaming
            const now = Date.now();
            const timeSinceLastHighlight = now - lastHighlightTimeRef.current;

            if (timeSinceLastHighlight >= HIGHLIGHT_THROTTLE_MS) {
                lastHighlightTimeRef.current = now;
                runHighlight(artifact.content);
            } else {
                if (pendingHighlightRef.current) {
                    clearTimeout(pendingHighlightRef.current);
                }
                pendingHighlightRef.current = setTimeout(() => {
                    lastHighlightTimeRef.current = Date.now();
                    runHighlight(artifact.content);
                    pendingHighlightRef.current = null;
                }, HIGHLIGHT_THROTTLE_MS - timeSinceLastHighlight);
            }
        } else {
            // For non-streaming, queue handles idle scheduling
            runHighlight(artifact.content);
        }

        return () => {
            if (pendingHighlightRef.current) {
                clearTimeout(pendingHighlightRef.current);
            }
        };
    }, [artifact.content, artifact.isStreaming, runHighlight]);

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

    // Auto-scroll to bottom during streaming
    useEffect(() => {
        if (!artifact.isStreaming || userHasScrolledRef.current || !scrollContainerRef.current) return;

        const currentLength = artifact.content.length;
        const isGrowing = currentLength > prevContentLengthRef.current;
        prevContentLengthRef.current = currentLength;

        if (isGrowing) {
            requestAnimationFrame(() => {
                if (scrollContainerRef.current) {
                    scrollContainerRef.current.scrollTop = scrollContainerRef.current.scrollHeight;
                }
            });
        }
    }, [artifact.isStreaming, artifact.content]);

    if (rawLines.length === 0) {
        return null;
    }

    const renderDuration = performance.now() - renderStart;
    if (renderDuration > 10 || rawLines.length > 100) {
        console.warn(`[CodeRenderer] Render: ${renderDuration.toFixed(0)}ms, ${rawLines.length} lines, ${artifact.content.length} chars`);
    }

    // Use same background color as FilePreview for consistency
    const bgColor = isDark ? 'color-mix(in srgb, var(--muted) 30%, var(--background))' : 'color-mix(in srgb, var(--muted) 80%, var(--background))';

    return (
        <ScrollArea className="h-full" ref={scrollContainerRef} style={{ backgroundColor: bgColor }}>
            <div className="w-max min-w-full">
                {rawLines.map((rawLine, lineIndex) => {
                    const hasHighlight = isHighlightValid && lineIndex < highlightedLines.length;
                    const isLastLine = lineIndex === rawLines.length - 1;

                    return (
                        <div key={lineIndex} className="flex font-mono text-[0.8125rem] leading-[1.5] whitespace-pre">
                            <span
                                className="sticky left-0 z-10 flex-shrink-0 min-w-[3rem] pr-4 pl-3 text-right text-muted-foreground/40 select-none"
                                style={{ backgroundColor: bgColor }}
                            >
                                {lineIndex + 1}
                            </span>
                            <span className="flex-1 pr-4">
                                {hasHighlight ? (
                                    <span dangerouslySetInnerHTML={{ __html: highlightedLines[lineIndex] || '' }} />
                                ) : (
                                    <span style={{ color: isDark ? '#abb2bf' : '#383a42' }}>{rawLine}</span>
                                )}
                                {artifact.isStreaming && isLastLine && (
                                    <span className="inline-block w-2 h-4 bg-primary animate-pulse rounded-sm ml-0.5 align-middle" />
                                )}
                            </span>
                        </div>
                    );
                })}
            </div>
            <ScrollBar orientation="horizontal" />
        </ScrollArea>
    );
});
