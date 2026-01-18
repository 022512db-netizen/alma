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

/**
 * Hook to create a sticky copy button that follows the scroll container
 */
function useStickyButton(containerRef: React.RefObject<HTMLDivElement | null>, buttonRef: React.RefObject<HTMLButtonElement | null>) {
    const [stickyState, setStickyState] = useState<{ isSticky: boolean; top: number; right: number } | null>(null);
    // Store the button's right position when it's not sticky
    const buttonRightRef = useRef<number | null>(null);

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

        const updateStickyState = () => {
            const containerRect = container.getBoundingClientRect();
            const scrollRect = scrollContainer!.getBoundingClientRect();
            const scrollContainerHeight = scrollRect.height;

            // Only enable sticky if code block is taller than the visible area
            if (containerRect.height <= scrollContainerHeight) {
                setStickyState(null);
                return;
            }

            // Capture button position when visible
            if (button && !stickyState?.isSticky) {
                const buttonRect = button.getBoundingClientRect();
                buttonRightRef.current = window.innerWidth - buttonRect.right;
            }

            // Button should be sticky when:
            // 1. The container's top is above the scroll container's top
            // 2. The container's bottom is still below the scroll container's top + some padding
            const shouldBeSticky = containerRect.top < scrollRect.top && containerRect.bottom > scrollRect.top + 50;

            if (shouldBeSticky && buttonRightRef.current !== null) {
                setStickyState({
                    isSticky: true,
                    top: scrollRect.top + 12, // Match header p-3 padding
                    right: buttonRightRef.current,
                });
            } else if (!shouldBeSticky) {
                setStickyState(null);
            }
        };

        scrollContainer.addEventListener('scroll', updateStickyState, { passive: true });
        window.addEventListener('resize', updateStickyState, { passive: true });

        // Initial check
        updateStickyState();

        return () => {
            scrollContainer?.removeEventListener('scroll', updateStickyState);
            window.removeEventListener('resize', updateStickyState);
        };
    }, [containerRef, buttonRef, stickyState?.isSticky]);

    return stickyState;
}

/**
 * Async code block component that uses our queue-based highlighter
 * instead of Streamdown's synchronous Shiki which blocks the main thread
 */
const AsyncCodeBlock = memo(function AsyncCodeBlock({ code, language, className, isStreaming = false }: AsyncCodeBlockProps) {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    const [highlightedHtml, setHighlightedHtml] = useState<string | null>(null);
    const [copied, setCopied] = useState(false);
    const containerRef = useRef<HTMLDivElement>(null);
    const buttonRef = useRef<HTMLButtonElement>(null);

    const stickyState = useStickyButton(containerRef, buttonRef);

    const handleCopy = useCallback(async () => {
        try {
            await navigator.clipboard.writeText(code);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        } catch (err) {
            console.error('Failed to copy code:', err);
        }
    }, [code]);

    useEffect(() => {
        // Skip highlighting during streaming to avoid flashing
        if (isStreaming) {
            setHighlightedHtml(null);
            return;
        }

        let cancelled = false;

        highlightCode(code, language, isDark)
            .then(html => {
                if (!cancelled) {
                    setHighlightedHtml(html);
                }
            })
            .catch(() => {
                // On error, keep showing plain text
            });

        return () => {
            cancelled = true;
        };
    }, [code, language, isDark, isStreaming]);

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
        <div ref={containerRef} className={cn('my-4 w-full rounded-xl border border-border', className)} data-language={language} data-streamdown="code-block">
            <div
                className="flex items-center justify-between rounded-t-xl bg-muted p-3 text-muted-foreground text-xs"
                data-language={language}
                data-streamdown="code-block-header"
            >
                <span className="ml-1 flex items-center gap-1.5 font-mono lowercase">
                    <LanguageIcon language={language} size={14} />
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
            {highlightedHtml ? (
                <div
                    className="p-4 text-sm overflow-x-auto [&_pre]:!bg-transparent [&_pre]:!p-0 [&_pre]:!m-0 [&_code]:!bg-transparent"
                    data-streamdown="code-block-body"
                    dangerouslySetInnerHTML={{ __html: highlightedHtml }}
                />
            ) : (
                <pre className="p-4 text-sm overflow-x-auto" style={plainTextStyle} data-streamdown="code-block-body">
                    <code>{code}</code>
                </pre>
            )}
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
            <code className={cn('rounded bg-muted px-1.5 py-0.5 font-mono text-sm', className)} data-streamdown="inline-code" {...props}>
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
    // Use position as a stable key to distinguish multiple infographic blocks
    if (language === 'infographic') {
        const positionKey = node?.position ? `${node.position.start.line}-${node.position.end.line}` : undefined;
        return <InfographicBlock key={positionKey} code={code} className={className} positionKey={positionKey} />;
    }

    // Use StrudelBlock for strudel/tidal live coding music
    if (language === 'strudel' || language === 'tidal') {
        return <StrudelBlock code={code} className={className} />;
    }

    return <AsyncCodeBlock code={code} language={language} className={className} isStreaming={isStreaming} />;
});
