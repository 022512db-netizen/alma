'use client';

import { cn } from '@/lib/utils';
import { type ComponentProps, memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Streamdown, defaultRemarkPlugins } from 'streamdown';
import { chatSynthManager } from '@/hooks/useChatSynth';
import { useSettings } from '@/hooks/useSettings';
import remarkMath from 'remark-math';
import { CitationPopover } from './citation-popover';
import type { WebSearchResultItem } from '@/types/chat';
import { createCitationMap } from '@/lib/webSearchUtils';
import { createPortal } from 'react-dom';

// Maximum code size for syntax highlighting (chars)
// Larger code blocks will be rendered as plain text to prevent UI freeze
const MAX_CODE_SIZE_FOR_HIGHLIGHT = 5000;

/**
 * Preprocess markdown to remove language tags from large code blocks.
 * This prevents Streamdown from triggering Shiki highlighting for large code,
 * which can freeze the UI for 40+ seconds.
 */
function preprocessMarkdownForLargeCodeBlocks(markdown: string): string {
    if (!markdown || typeof markdown !== 'string') return markdown;

    // Match code blocks: ```language\n...content...\n```
    // We need to find large code blocks and remove their language tag
    const codeBlockRegex = /```(\w+)?\n([\s\S]*?)```/g;

    return markdown.replace(codeBlockRegex, (match, language, content) => {
        // If no language or content is small enough, keep as-is
        if (!language || content.length <= MAX_CODE_SIZE_FOR_HIGHLIGHT) {
            return match;
        }

        // Large code block - remove language to skip Shiki highlighting
        console.log(`[ResponseWithCitations] Skipping syntax highlight for large code block (${content.length} chars, lang: ${language})`);
        return '```\n' + content + '```';
    });
}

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

interface CitationPortalProps {
    index: number;
    source: WebSearchResultItem;
    container: HTMLElement;
}

const CitationPortal = memo(function CitationPortal({ index, source, container }: CitationPortalProps) {
    return createPortal(<CitationPopover index={index} source={source} />, container);
});

// Pattern to match citations - but NOT markdown links
const CITATION_PATTERN = /\[(\d+(?:\s*[-,]\s*\d+)*)\](?!\()/g;

/**
 * Process all citation patterns in a container and replace with citation containers
 * Only call this after streaming is complete to avoid conflicts with React
 */
function processCitations(
    container: HTMLElement,
    citationMap: Map<number, WebSearchResultItem>
): Array<{ index: number; source: WebSearchResultItem; container: HTMLElement }> {
    if (citationMap.size === 0) {
        return [];
    }

    const newCitationElements: Array<{ index: number; source: WebSearchResultItem; container: HTMLElement }> = [];

    // Find all text nodes containing citation patterns
    const walker = document.createTreeWalker(container, NodeFilter.SHOW_TEXT, {
        acceptNode: node => {
            const text = node.textContent || '';
            if (/\[\d+/.test(text)) {
                return NodeFilter.FILTER_ACCEPT;
            }
            return NodeFilter.FILTER_SKIP;
        },
    });

    const nodesToProcess: Text[] = [];
    let textNode: Text | null;
    while ((textNode = walker.nextNode() as Text | null)) {
        nodesToProcess.push(textNode);
    }

    // Process nodes
    for (const node of nodesToProcess) {
        const text = node.textContent || '';
        const matches: Array<{ fullMatch: string; indices: number[]; startIndex: number }> = [];

        CITATION_PATTERN.lastIndex = 0;
        let match;

        while ((match = CITATION_PATTERN.exec(text)) !== null) {
            const content = match[1];
            const indices: number[] = [];

            // Handle ranges like "1-3"
            const rangeMatch = content.match(/^(\d+)\s*-\s*(\d+)$/);
            if (rangeMatch) {
                const start = parseInt(rangeMatch[1], 10);
                const end = parseInt(rangeMatch[2], 10);
                for (let i = start; i <= end; i++) {
                    if (citationMap.has(i)) indices.push(i);
                }
            } else {
                // Handle comma-separated like "1,2,3"
                const numbers = content.split(/\s*,\s*/);
                for (const num of numbers) {
                    const parsed = parseInt(num.trim(), 10);
                    if (!isNaN(parsed) && citationMap.has(parsed)) {
                        indices.push(parsed);
                    }
                }
            }

            if (indices.length > 0) {
                matches.push({ fullMatch: match[0], indices, startIndex: match.index });
            }
        }

        if (matches.length === 0) continue;

        const fragment = document.createDocumentFragment();
        let lastIndex = 0;

        for (const { fullMatch, indices, startIndex } of matches) {
            if (startIndex > lastIndex) {
                fragment.appendChild(document.createTextNode(text.slice(lastIndex, startIndex)));
            }

            for (const idx of indices) {
                const source = citationMap.get(idx);
                if (source) {
                    const citationContainer = document.createElement('span');
                    citationContainer.className = 'citation-portal-container inline';
                    citationContainer.dataset.citationIndex = String(idx);
                    fragment.appendChild(citationContainer);
                    newCitationElements.push({ index: idx, source, container: citationContainer });
                }
            }

            lastIndex = startIndex + fullMatch.length;
        }

        if (lastIndex < text.length) {
            fragment.appendChild(document.createTextNode(text.slice(lastIndex)));
        }

        if (node.parentNode) {
            node.parentNode.replaceChild(fragment, node);
        }
    }

    return newCitationElements;
}

export const ResponseWithCitations = memo(
    ({ className, isStreaming = false, searchResults = [], components, children, ...props }: ResponseWithCitationsProps) => {
        const containerRef = useRef<HTMLDivElement>(null);
        const previousContentRef = useRef(children);
        const charCounterRef = useRef(0);
        const lastCursorPosRef = useRef<{ left: number; top: number } | null>(null);
        const { settings } = useSettings();
        const [citationElements, setCitationElements] = useState<Array<{ index: number; source: WebSearchResultItem; container: HTMLElement }>>([]);

        // Preprocess markdown to skip syntax highlighting for large code blocks
        const processedChildren = useMemo(() => {
            if (typeof children === 'string') {
                return preprocessMarkdownForLargeCodeBlocks(children);
            }
            return children;
        }, [children]);

        // Create citation map from search results
        const citationMap = useMemo(() => createCitationMap(searchResults), [searchResults]);

        // Track content for detecting changes
        const contentRef = useRef(children);
        const searchResultsLengthRef = useRef(searchResults.length);

        // Process citations during streaming with delay to avoid conflicts with Streamdown
        useEffect(() => {
            // Reset citation elements when search results change
            const searchResultsChanged = searchResultsLengthRef.current !== searchResults.length;
            if (searchResultsChanged) {
                setCitationElements([]);
                searchResultsLengthRef.current = searchResults.length;
            }

            // Don't process if no citations
            if (citationMap.size === 0) {
                return;
            }

            // Track content changes
            contentRef.current = children;

            // Use setTimeout to delay processing slightly to avoid conflicts with Streamdown
            // This allows Streamdown to complete its DOM updates first
            let cancelled = false;
            const timeoutId = setTimeout(() => {
                if (cancelled) return;

                const container = containerRef.current;
                if (!container) return;

                // Check if container has content
                const hasContent = container.textContent && container.textContent.trim().length > 0;
                if (!hasContent && typeof children === 'string' && children.length > 0) {
                    return;
                }

                // Process citations - this will only affect text nodes that haven't been processed
                const newElements = processCitations(container, citationMap);
                if (newElements.length > 0) {
                    setCitationElements(prev => [...prev, ...newElements]);
                }
            }, 150); // 150ms delay to let Streamdown settle

            return () => {
                cancelled = true;
                clearTimeout(timeoutId);
            };
        }, [citationMap, children, searchResults.length]);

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
            let currentNode: Node | null;
            while ((currentNode = walker.nextNode())) {
                if ((currentNode as Text).textContent && (currentNode as Text).textContent!.length > 0) {
                    lastTextNode = currentNode as Text;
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
            const currentContent = typeof children === 'string' ? children : '';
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

            if (!isStreaming && previousContentRef.current !== children) {
                charCounterRef.current = 0;
                lastCursorPosRef.current = null;
            }

            previousContentRef.current = children;
        }, [isStreaming, children, settings?.chat.soundEffects, getCursorPosition, createTrailElement]);

        useEffect(() => {
            return () => {
                charCounterRef.current = 0;
            };
        }, []);

        // Merge custom components
        const mergedComponents = useMemo(
            () => ({
                a: ExternalLink,
                ...components,
            }),
            [components]
        );

        const [singleDollarTextMath, setSingleDollarTextMath] = useState(settings?.chat.singleDollarTextMath ?? false);
        useEffect(() => {
            setSingleDollarTextMath(settings?.chat.singleDollarTextMath ?? false);
        }, [settings?.chat.singleDollarTextMath]);

        // Manually remove streaming-response class when streaming ends
        // This avoids the flicker caused by key change while ensuring cursor is removed
        useEffect(() => {
            if (!isStreaming && containerRef.current) {
                const streamingEl = containerRef.current.querySelector('.streaming-response');
                if (streamingEl) {
                    streamingEl.classList.remove('streaming-response');
                }
            }
        }, [isStreaming]);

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
                    key={`streamdown-${singleDollarTextMath}`}
                    className={cn('size-full [&>*:first-child]:mt-0 [&>*:last-child]:mb-0', isStreaming && 'streaming-response', className)}
                    components={mergedComponents}
                    remarkPlugins={remarkPlugins}
                    {...props}
                >
                    {processedChildren}
                </Streamdown>
                {citationElements.map(({ index, source, container }, i) => (
                    <CitationPortal key={`citation-${index}-${i}`} index={index} source={source} container={container} />
                ))}
            </div>
        );
    },
    (prevProps, nextProps) =>
        prevProps.children === nextProps.children && prevProps.isStreaming === nextProps.isStreaming && prevProps.searchResults === nextProps.searchResults
);

ResponseWithCitations.displayName = 'ResponseWithCitations';
