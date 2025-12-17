'use client';

import { cn } from '@/lib/utils';
import { type ComponentProps, memo, useCallback, useEffect, useMemo, useRef, useState, Fragment } from 'react';
import { Streamdown, defaultRemarkPlugins } from 'streamdown';
import { chatSynthManager } from '@/hooks/useChatSynth';
import { useSettings } from '@/hooks/useSettings';
import remarkMath from 'remark-math';
import { CitationPopover } from './citation-popover';
import type { WebSearchResultItem } from '@/types/chat';
import { createCitationMap } from '@/lib/webSearchUtils';
import type { ReactNode } from 'react';

type ResponseWithCitationsProps = ComponentProps<typeof Streamdown> & {
    isStreaming?: boolean;
    searchResults?: WebSearchResultItem[];
};

// Custom link component that opens URLs in the default browser
const ExternalLink = ({ href, className, children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => {
    const handleClick = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement>) => {
            if (href && (href.startsWith('http://') || href.startsWith('https://'))) {
                e.preventDefault();
                window.systemFile?.openExternal(href).catch(err => {
                    console.error('Failed to open external URL:', err);
                });
            }
        },
        [href]
    );

    const isIncomplete = href === 'streamdown:incomplete-link';

    return (
        <a
            href={href}
            className={cn('wrap-anywhere font-medium text-primary underline', className)}
            data-incomplete={isIncomplete}
            data-streamdown="link"
            rel="noreferrer"
            target="_blank"
            onClick={handleClick}
            {...props}
        >
            {children}
        </a>
    );
};

/**
 * Parse text and replace citation markers with CitationPopover components
 * Handles patterns like [1], [2], [1,2], [1-3], [1, 2, 3]
 */
function renderTextWithCitations(text: string, citationMap: Map<number, WebSearchResultItem>): ReactNode[] {
    if (citationMap.size === 0) {
        return [text];
    }

    const result: ReactNode[] = [];
    // Match patterns like [1], [2], [1,2], [1-3], [1, 2, 3] - but NOT markdown links like [text](url)
    // Use negative lookahead to exclude markdown links
    const citationPattern = /\[(\d+(?:\s*[-,]\s*\d+)*)\](?!\()/g;
    let lastIndex = 0;
    let match;
    let keyCounter = 0;

    while ((match = citationPattern.exec(text)) !== null) {
        // Add text before the citation
        if (match.index > lastIndex) {
            result.push(text.slice(lastIndex, match.index));
        }

        // Parse the citation indices
        const content = match[1];
        const indices: number[] = [];

        // Handle ranges like "1-3"
        const rangeMatch = content.match(/^(\d+)\s*-\s*(\d+)$/);
        if (rangeMatch) {
            const start = parseInt(rangeMatch[1], 10);
            const end = parseInt(rangeMatch[2], 10);
            for (let i = start; i <= end; i++) {
                indices.push(i);
            }
        } else {
            // Handle comma-separated like "1,2,3" or "1, 2, 3"
            const numbers = content.split(/\s*,\s*/);
            for (const num of numbers) {
                const parsed = parseInt(num.trim(), 10);
                if (!isNaN(parsed)) {
                    indices.push(parsed);
                }
            }
        }

        // Filter to only valid indices that exist in the citation map
        const validIndices = indices.filter(i => citationMap.has(i));

        if (validIndices.length > 0) {
            // Render citation popovers
            result.push(
                <Fragment key={`citation-group-${keyCounter++}`}>
                    {validIndices.map((index, i) => {
                        const source = citationMap.get(index);
                        if (!source) return null;
                        return <CitationPopover key={`citation-${index}-${i}`} index={index} source={source} />;
                    })}
                </Fragment>
            );
        } else {
            // Keep the original text if no valid citations
            result.push(match[0]);
        }

        lastIndex = match.index + match[0].length;
    }

    // Add remaining text
    if (lastIndex < text.length) {
        result.push(text.slice(lastIndex));
    }

    return result;
}

/**
 * Custom paragraph component that processes citations within text
 */
const createParagraphWithCitations = (citationMap: Map<number, WebSearchResultItem>) => {
    return function ParagraphWithCitations({ children, ...props }: React.HTMLAttributes<HTMLParagraphElement>) {
        const processedChildren = useMemo(() => {
            if (!children) return children;

            // Process each child
            const processChild = (child: ReactNode): ReactNode => {
                if (typeof child === 'string') {
                    const processed = renderTextWithCitations(child, citationMap);
                    return processed.length === 1 && typeof processed[0] === 'string' ? processed[0] : <Fragment>{processed}</Fragment>;
                }
                return child;
            };

            if (Array.isArray(children)) {
                return children.map((child, index) => <Fragment key={index}>{processChild(child)}</Fragment>);
            }

            return processChild(children);
        }, [children]);

        return <p {...props}>{processedChildren}</p>;
    };
};

export const ResponseWithCitations = memo(
    ({ className, isStreaming = false, searchResults = [], components, ...props }: ResponseWithCitationsProps) => {
        const containerRef = useRef<HTMLDivElement>(null);
        const previousContentRef = useRef(props.children);
        const charCounterRef = useRef(0);
        const lastCursorPosRef = useRef<{ left: number; top: number } | null>(null);
        const { settings } = useSettings();

        // Create citation map from search results
        const citationMap = useMemo(() => createCitationMap(searchResults), [searchResults]);

        // Create trail element for comet effect
        const createTrailElement = useCallback((fromLeft: number, toLeft: number, top: number) => {
            const container = containerRef.current;
            if (!container) return;

            const trail = document.createElement('div');
            const movingRight = toLeft > fromLeft;
            const adjustedToLeft = movingRight ? toLeft + 8 : toLeft - 8;
            const width = Math.abs(adjustedToLeft - fromLeft);

            trail.className = `streaming-cursor-trail ${movingRight ? 'moving-right' : 'moving-left'}`;
            trail.style.left = `${Math.min(fromLeft, adjustedToLeft)}px`;
            trail.style.top = `${top}px`;
            trail.style.width = `${width}px`;
            container.appendChild(trail);

            trail.addEventListener('animationend', () => {
                trail.remove();
            });
        }, []);

        // Get cursor position
        const getCursorPosition = useCallback(() => {
            const container = containerRef.current;
            if (!container) return null;

            const streamingEl = container.querySelector('.streaming-response');
            if (!streamingEl) return null;

            const walker = document.createTreeWalker(streamingEl, NodeFilter.SHOW_TEXT, null);

            let lastTextNode: Text | null = null;
            let node: Node | null;
            while ((node = walker.nextNode())) {
                if ((node as Text).textContent && (node as Text).textContent!.length > 0) {
                    lastTextNode = node as Text;
                }
            }

            const containerRect = container.getBoundingClientRect();

            if (!lastTextNode || lastTextNode.length === 0) {
                const lastChild = streamingEl.lastElementChild;
                if (!lastChild) return null;
                const rect = lastChild.getBoundingClientRect();
                return {
                    left: rect.right - containerRect.left,
                    top: rect.top - containerRect.top + rect.height / 2,
                };
            }

            const range = document.createRange();
            try {
                range.setStart(lastTextNode, lastTextNode.length);
                range.setEnd(lastTextNode, lastTextNode.length);

                const rects = range.getClientRects();
                if (rects.length > 0) {
                    const rect = rects[rects.length - 1];
                    return {
                        left: rect.right - containerRect.left,
                        top: rect.top - containerRect.top + rect.height / 2,
                    };
                }

                const boundingRect = range.getBoundingClientRect();
                if (boundingRect.width > 0 || boundingRect.height > 0) {
                    return {
                        left: boundingRect.right - containerRect.left,
                        top: boundingRect.top - containerRect.top + boundingRect.height / 2,
                    };
                }
            } catch {
                // Range operations can fail
            }

            const parentEl = lastTextNode.parentElement;
            if (parentEl) {
                const rect = parentEl.getBoundingClientRect();
                return {
                    left: rect.right - containerRect.left,
                    top: rect.top - containerRect.top + rect.height / 2,
                };
            }

            return null;
        }, []);

        // Initialize synth with settings
        useEffect(() => {
            const soundConfig = settings?.chat.soundEffects;
            if (soundConfig?.enabled && soundConfig.synthPreset !== 'off') {
                chatSynthManager.initialize();
                chatSynthManager.setVolume(soundConfig.volume);
                chatSynthManager.setPreset(soundConfig.synthPreset);
            }
        }, [settings?.chat.soundEffects]);

        // Track content changes
        useEffect(() => {
            const currentContent = typeof props.children === 'string' ? props.children : '';
            const previousContent = typeof previousContentRef.current === 'string' ? previousContentRef.current : '';
            const contentChanged = currentContent !== previousContent;
            const contentIncreased = currentContent.length > previousContent.length;

            if (isStreaming && contentChanged && contentIncreased) {
                const soundConfig = settings?.chat.soundEffects;
                if (soundConfig?.enabled && soundConfig.synthPreset !== 'off') {
                    const newCharsCount = currentContent.length - previousContent.length;
                    for (let i = 0; i < newCharsCount; i++) {
                        charCounterRef.current++;
                        if (charCounterRef.current % 2 === 0) {
                            chatSynthManager.playNote();
                        }
                    }
                }

                const lastPos = lastCursorPosRef.current;
                requestAnimationFrame(() => {
                    requestAnimationFrame(() => {
                        const newPos = getCursorPosition();
                        if (newPos) {
                            if (lastPos) {
                                if (Math.abs(lastPos.top - newPos.top) < 5 && Math.abs(lastPos.left - newPos.left) > 2) {
                                    createTrailElement(lastPos.left, newPos.left, newPos.top);
                                }
                            }
                            lastCursorPosRef.current = newPos;
                        }
                    });
                });
            }

            if (!isStreaming && previousContentRef.current !== props.children) {
                charCounterRef.current = 0;
                lastCursorPosRef.current = null;
            }

            previousContentRef.current = props.children;
        }, [isStreaming, props.children, settings?.chat.soundEffects, getCursorPosition, createTrailElement]);

        useEffect(() => {
            return () => {
                charCounterRef.current = 0;
            };
        }, []);

        // Create custom components with citation support
        const mergedComponents = useMemo(() => {
            const ParagraphWithCitations = createParagraphWithCitations(citationMap);
            return {
                a: ExternalLink,
                p: ParagraphWithCitations,
                ...components,
            };
        }, [citationMap, components]);

        const [singleDollarTextMath, setSingleDollarTextMath] = useState(settings?.chat.singleDollarTextMath ?? false);
        useEffect(() => {
            setSingleDollarTextMath(settings?.chat.singleDollarTextMath ?? false);
        }, [settings?.chat.singleDollarTextMath]);

        const remarkPlugins = useMemo(() => {
            return Object.entries(defaultRemarkPlugins).map(([key, plugin]) => {
                if (key === 'math') {
                    return [remarkMath, { singleDollarTextMath }] as const;
                }
                return plugin;
            }) as Parameters<typeof Streamdown>[0]['remarkPlugins'];
        }, [singleDollarTextMath]);

        return (
            <div ref={containerRef} className="relative">
                <Streamdown
                    key={`streamdown-${singleDollarTextMath}-${isStreaming}`}
                    className={cn('size-full [&>*:first-child]:mt-0 [&>*:last-child]:mb-0', isStreaming && 'streaming-response', className)}
                    components={mergedComponents}
                    remarkPlugins={remarkPlugins}
                    {...props}
                />
            </div>
        );
    },
    (prevProps, nextProps) =>
        prevProps.children === nextProps.children && prevProps.isStreaming === nextProps.isStreaming && prevProps.searchResults === nextProps.searchResults
);

ResponseWithCitations.displayName = 'ResponseWithCitations';
