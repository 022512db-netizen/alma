'use client';

import { cn } from '@/lib/utils';
import { memo, useState, useEffect, useMemo, useCallback, useRef, type ReactNode, isValidElement } from 'react';
import { createPortal } from 'react-dom';
import { highlightCode } from '@/lib/shikiHighlighter';
import { useTheme } from '@/hooks';
import { InfographicBlock } from './infographic-block';
import { StrudelBlock } from './strudel-block';
import { LanguageIcon } from './language-icon';
import { Check, Copy } from 'lucide-react';
import { useStreamingContext } from './streaming-context';

// Pattern to extract language from className
const LANGUAGE_PATTERN = /language-([^\s]+)/;

interface CodeProps {
    node?: {
        position?: {
            start: { line: number };
            end: { line: number };
        };
    };
    className?: string;
    children?: ReactNode;
    isStreaming?: boolean;
}

interface AsyncCodeBlockProps {
    code: string;
    language: string;
    className?: string;
    isStreaming?: boolean;
}

const STREAMING_HIGHLIGHT_THROTTLE_MS = 250;
const CODE_SEGMENT_PATTERN = /\s+|[A-Za-z0-9_$]+|./g;
const SHIKI_TOKEN_PATTERN = /<span\b[^>]*>[\s\S]*?<\/span>|[^<]+/g;

function splitCodeSegments(line: string): string[] {
    return line.match(CODE_SEGMENT_PATTERN) ?? [];
}

function renderStreamingCodeLine(rawLine: string, keyPrefix: string | number) {
    if (rawLine.length === 0) {
        return (
            <span className="animate-fade-in" data-streaming-code-token={`${keyPrefix}:empty`}>
                {'\u00A0'}
            </span>
        );
    }

    return splitCodeSegments(rawLine).map((segment, segmentIndex) => {
        const key = `${keyPrefix}:${segmentIndex}`;
        if (/^\s+$/.test(segment)) {
            return <span key={key}>{segment}</span>;
        }
        return (
            <span key={key} className="animate-fade-in" data-streaming-code-token={key}>
                {segment}
            </span>
        );
    });
}

function getShikiLineInnerHtml(lineHtml: string): string {
    if (!lineHtml) return '';
    const firstClose = lineHtml.indexOf('>');
    const lastClose = lineHtml.lastIndexOf('</span>');
    if (firstClose === -1 || lastClose === -1 || lastClose <= firstClose) return lineHtml;
    return lineHtml.slice(firstClose + 1, lastClose);
}

function renderStreamingHighlightedLine(lineHtml: string, keyPrefix: string | number) {
    const innerHtml = getShikiLineInnerHtml(lineHtml);
    const tokens = innerHtml.match(SHIKI_TOKEN_PATTERN) ?? [];

    if (tokens.length === 0) {
        return (
            <span className="animate-fade-in" data-streaming-code-token={`${keyPrefix}:highlight-empty`}>
                {'\u00A0'}
            </span>
        );
    }

    return tokens.map((tokenHtml, tokenIndex) => {
        const key = `${keyPrefix}:highlight:${tokenIndex}`;
        return <span key={key} className="animate-fade-in" data-streaming-code-token={key} dangerouslySetInnerHTML={{ __html: tokenHtml }} />;
    });
}

function parseShikiLines(highlightedHtml: string): string[] {
    const codeMatch = highlightedHtml.match(/<code[^>]*>([\s\S]*?)<\/code>/);
    if (!codeMatch) return [];

    const codeContent = codeMatch[1];
    const lineStartRegex = /<span class="line"[^>]*>/g;
    let match;
    const starts: number[] = [];

    while ((match = lineStartRegex.exec(codeContent)) !== null) {
        starts.push(match.index);
    }

    const result: string[] = [];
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
        result.push(line);
    }

    return result;
}

/**
 * Hook to create a sticky copy button that follows the scroll container
 */
function useStickyButton(containerRef: React.RefObject<HTMLDivElement | null>, buttonRef: React.RefObject<HTMLButtonElement | null>) {
    const [stickyState, setStickyState] = useState<{ isSticky: boolean; top: number; right: number } | null>(null);
    const stickyStateRef = useRef<{ isSticky: boolean; top: number; right: number } | null>(null);
    // Store the button's right position when it's not sticky
    const buttonRightRef = useRef<number | null>(null);

    const setStickyStateIfChanged = useCallback((nextState: { isSticky: boolean; top: number; right: number } | null) => {
        const prev = stickyStateRef.current;
        const hasChanged =
            !prev ||
            !nextState ||
            prev.isSticky !== nextState.isSticky ||
            Math.abs(prev.top - nextState.top) >= 1 ||
            Math.abs(prev.right - nextState.right) >= 1;

        if (!hasChanged) {
            return;
        }

        stickyStateRef.current = nextState;
        setStickyState(nextState);
    }, []);

    useEffect(() => {
        const container = containerRef.current;
        const button = buttonRef.current;
        if (!container) return;

        // Find the scroll container (the element with overflow-y-auto)
        let scrollContainer: HTMLElement | null = container.parentElement;
        while (scrollContainer && !scrollContainer.classList.contains('overflow-y-auto')) {
            scrollContainer = scrollContainer.parentElement;
        }
        if (!scrollContainer) return;

        let animationFrameId: number | null = null;
        const STICKY_ENTER_THRESHOLD_PX = 12;
        const STICKY_EXIT_THRESHOLD_PX = 4;

        const updateStickyState = () => {
            const containerRect = container.getBoundingClientRect();
            const scrollRect = scrollContainer.getBoundingClientRect();
            const scrollContainerHeight = scrollRect.height;

            // Only enable sticky if code block is taller than the visible area
            if (containerRect.height <= scrollContainerHeight) {
                setStickyStateIfChanged(null);
                return;
            }

            // Capture button position when visible
            if (button && !stickyStateRef.current?.isSticky) {
                const buttonRect = button.getBoundingClientRect();
                buttonRightRef.current = window.innerWidth - buttonRect.right;
            }

            // Button should be sticky when:
            // 1. The container's top is above the scroll container's top
            // 2. The container's bottom is still below the scroll container's top + some padding
            const topOffset = containerRect.top - scrollRect.top;
            const bottomVisible = containerRect.bottom > scrollRect.top + 50;
            const isCurrentlySticky = Boolean(stickyStateRef.current?.isSticky);
            const shouldBeSticky = isCurrentlySticky
                ? topOffset < STICKY_EXIT_THRESHOLD_PX && bottomVisible
                : topOffset < -STICKY_ENTER_THRESHOLD_PX && bottomVisible;

            if (shouldBeSticky && buttonRightRef.current !== null) {
                setStickyStateIfChanged({
                    isSticky: true,
                    top: Math.round(scrollRect.top + 12), // Match header p-3 padding
                    right: Math.round(buttonRightRef.current),
                });
            } else {
                setStickyStateIfChanged(null);
            }
        };

        const scheduleUpdate = () => {
            if (animationFrameId !== null) return;
            animationFrameId = window.requestAnimationFrame(() => {
                animationFrameId = null;
                updateStickyState();
            });
        };

        scrollContainer.addEventListener('scroll', scheduleUpdate, { passive: true });
        window.addEventListener('resize', scheduleUpdate, { passive: true });

        // Initial check
        scheduleUpdate();

        return () => {
            if (animationFrameId !== null) {
                window.cancelAnimationFrame(animationFrameId);
                animationFrameId = null;
            }
            scrollContainer?.removeEventListener('scroll', scheduleUpdate);
            window.removeEventListener('resize', scheduleUpdate);
        };
    }, [containerRef, buttonRef, setStickyStateIfChanged]);

    return stickyState;
}

/**
 * Async code block component that uses our queue-based highlighter
 * instead of Streamdown's synchronous Shiki which blocks the main thread
 */
const AsyncCodeBlock = memo(function AsyncCodeBlock({ code, language, className, isStreaming = false }: AsyncCodeBlockProps) {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const [highlightedLines, setHighlightedLines] = useState<string[]>([]);
    const [highlightedContent, setHighlightedContent] = useState<string>('');
    const [copied, setCopied] = useState(false);
    const containerRef = useRef<HTMLDivElement>(null);
    const buttonRef = useRef<HTMLButtonElement>(null);
    const lastHighlightTimeRef = useRef(0);
    const pendingHighlightRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const highlightRequestIdRef = useRef(0);

    const stickyState = useStickyButton(containerRef, buttonRef);
    const rawLines = useMemo(() => code.split('\n'), [code]);

    const handleCopy = useCallback(async () => {
        try {
            await navigator.clipboard.writeText(code);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        } catch (err) {
            console.error('Failed to copy code:', err);
        }
    }, [code]);

    const runHighlight = useCallback(
        (contentToHighlight: string) => {
            const requestId = ++highlightRequestIdRef.current;
            highlightCode(contentToHighlight, language, isDark)
                .then(html => {
                    if (requestId !== highlightRequestIdRef.current) return;
                    setHighlightedLines(parseShikiLines(html));
                    setHighlightedContent(contentToHighlight);
                })
                .catch(() => {
                    if (requestId !== highlightRequestIdRef.current) return;
                    setHighlightedLines([]);
                    setHighlightedContent('');
                });
        },
        [language, isDark]
    );

    useEffect(() => {
        if (!code) {
            setHighlightedLines([]);
            setHighlightedContent('');
            return;
        }

        if (isStreaming) {
            const now = Date.now();
            const elapsed = now - lastHighlightTimeRef.current;

            if (elapsed >= STREAMING_HIGHLIGHT_THROTTLE_MS) {
                lastHighlightTimeRef.current = now;
                runHighlight(code);
            } else {
                if (pendingHighlightRef.current) {
                    clearTimeout(pendingHighlightRef.current);
                }
                pendingHighlightRef.current = setTimeout(() => {
                    lastHighlightTimeRef.current = Date.now();
                    runHighlight(code);
                    pendingHighlightRef.current = null;
                }, STREAMING_HIGHLIGHT_THROTTLE_MS - elapsed);
            }
        } else {
            if (pendingHighlightRef.current) {
                clearTimeout(pendingHighlightRef.current);
                pendingHighlightRef.current = null;
            }
            lastHighlightTimeRef.current = Date.now();
            runHighlight(code);
        }

        return () => {
            if (pendingHighlightRef.current) {
                clearTimeout(pendingHighlightRef.current);
                pendingHighlightRef.current = null;
            }
        };
    }, [code, isStreaming, runHighlight]);

    const isHighlightValid = isStreaming
        ? highlightedContent.length > 0 && code.startsWith(highlightedContent.slice(0, Math.min(100, highlightedContent.length)))
        : highlightedContent === code;
    const highlightedRawLines = useMemo(() => highlightedContent.split('\n'), [highlightedContent]);

    const plainTextStyle = useMemo(
        () => ({
            color: isDark ? '#abb2bf' : '#383a42',
            backgroundColor: isDark ? '#282c34' : '#fafafa',
        }),
        [isDark]
    );

    const copyButton = (
        <button
            ref={buttonRef}
            onClick={handleCopy}
            className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted-foreground/10 hover:text-foreground"
            title={copied ? 'Copied!' : 'Copy code'}
        >
            {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
        </button>
    );

    return (
        <div
            ref={containerRef}
            className={cn('my-4 w-full overflow-hidden rounded-xl border border-border', className)}
            data-language={language}
            data-streamdown="code-block"
        >
            <div
                className="flex items-center justify-between bg-muted px-3 py-1 text-muted-foreground text-xs"
                data-language={language}
                data-streamdown="code-block-header"
            >
                <span className="ml-1 flex items-center gap-1.5 font-mono lowercase">
                    <LanguageIcon language={language} size={12} />
                    {language}
                </span>
                {!stickyState?.isSticky && copyButton}
            </div>
            {stickyState?.isSticky &&
                createPortal(
                    <button
                        onClick={handleCopy}
                        className="fixed z-[100] flex items-center gap-1 rounded px-2 py-1 text-muted-foreground transition-colors hover:text-foreground"
                        style={{
                            top: stickyState.top,
                            right: stickyState.right,
                        }}
                        title={copied ? 'Copied!' : 'Copy code'}
                    >
                        {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                    </button>,
                    document.body
                )}
            <pre className="p-4 text-sm overflow-x-auto" style={plainTextStyle} data-streamdown="code-block-body">
                {rawLines.map((rawLine, lineIndex) => {
                    const hasHighlight = isHighlightValid && lineIndex < highlightedLines.length;
                    const highlightedRawLine = highlightedRawLines[lineIndex] ?? '';
                    const unhighlightedTail =
                        isStreaming && hasHighlight && rawLine.startsWith(highlightedRawLine) ? rawLine.slice(highlightedRawLine.length) : '';
                    return (
                        <div key={lineIndex} className="font-mono leading-[1.5] whitespace-pre">
                            {hasHighlight && isStreaming ? (
                                <>
                                    {renderStreamingHighlightedLine(highlightedLines[lineIndex] || '', lineIndex)}
                                    {unhighlightedTail ? renderStreamingCodeLine(unhighlightedTail, `${lineIndex}:tail`) : null}
                                </>
                            ) : hasHighlight ? (
                                <span dangerouslySetInnerHTML={{ __html: highlightedLines[lineIndex] || '' }} />
                            ) : isStreaming ? (
                                renderStreamingCodeLine(rawLine, lineIndex)
                            ) : (
                                <span>{rawLine.length > 0 ? rawLine : '\u00A0'}</span>
                            )}
                        </div>
                    );
                })}
            </pre>
        </div>
    );
});

/**
 * Custom code component for Streamdown that handles both inline code and code blocks
 * Uses async highlighting for code blocks to prevent UI blocking
 */
export const AsyncCode = memo(function AsyncCode({ node, className, children, isStreaming: isStreamingProp, ...props }: CodeProps) {
    // Use context for streaming state, with prop as fallback
    const isStreamingFromContext = useStreamingContext();
    const isStreaming = isStreamingProp ?? isStreamingFromContext;

    // Check if this is inline code (single line)
    const isInline = node?.position?.start.line === node?.position?.end.line;

    if (isInline) {
        return (
            <code className={cn('rounded bg-muted text-foreground px-1.5 py-0.5 font-mono text-sm', className)} data-streamdown="inline-code" {...props}>
                {children}
            </code>
        );
    }

    // Extract language from className
    const langMatch = className?.match(LANGUAGE_PATTERN);
    const language = langMatch?.[1] ?? '';

    // Extract code content from children
    let code = '';
    if (
        isValidElement(children) &&
        children.props &&
        typeof children.props === 'object' &&
        'children' in children.props &&
        typeof children.props.children === 'string'
    ) {
        code = children.props.children;
    } else if (typeof children === 'string') {
        code = children;
    }

    // Use InfographicBlock for infographic DSL
    // Use only start line as stable key — end line changes during streaming and would
    // cause React to remount the entire component on every token, producing jitter.
    if (language === 'infographic') {
        const positionKey = node?.position ? `infographic-${node.position.start.line}` : undefined;
        return <InfographicBlock key={positionKey} code={code} className={className} positionKey={positionKey} />;
    }

    // Use StrudelBlock for strudel/tidal live coding music
    if (language === 'strudel' || language === 'tidal') {
        return <StrudelBlock code={code} className={className} />;
    }

    return <AsyncCodeBlock code={code} language={language} className={className} isStreaming={isStreaming} />;
});
