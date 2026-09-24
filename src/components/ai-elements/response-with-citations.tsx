'use client';

import { cn } from '@/lib/utils';
import { type ComponentProps, memo, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Streamdown, defaultRemarkPlugins, defaultRehypePlugins } from 'streamdown';
import { chatSynthManager } from '@/hooks/useChatSynth';
import { useSettings } from '@/hooks/useSettings';
import remarkMath from 'remark-math';
import { CitationPopover } from './citation-popover';
import { AsyncCode } from './async-code-block';
import { PreviewLinkChip } from './preview-link';
import { WebLink } from './web-link';
import { parsePreviewUrl } from '@/lib/previewLink';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { useOpenHttpLink } from '@/hooks/useOpenHttpLink';
import { StreamingContext } from './streaming-context';
import type { WebSearchResultItem } from '@/types/chat';
import { createCitationMap } from '@/lib/webSearchUtils';
import { createPortal } from 'react-dom';
import { StreamingErrorBoundary } from '@/components/ErrorBoundary';
import { useDelayedAnimated } from '@/hooks/useDelayedAnimated';
import { useSmoothStreamContent } from '@/hooks/useSmoothStreamContent';
import { fadeComponents } from './fadeText';
import { withGfmOptions } from '@/lib/markdownGfm';

type ResponseWithCitationsProps = ComponentProps<typeof Streamdown> & {
    isStreaming?: boolean;
    searchResults?: WebSearchResultItem[];
};

// Custom link component that keeps evidence in Alma's built-in browser by
// default. Cmd/Ctrl+click and the user's setting still opt into the system
// browser through the shared hook.
const ExternalLink = ({ href, className, children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => {
    const workspaceCtx = useContext(ArtifactWorkspaceContext);
    const openHttpLink = useOpenHttpLink();
    const handleClick = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement>) => {
            if (href && (href.startsWith('http://') || href.startsWith('https://'))) {
                e.preventDefault();
                openHttpLink(href, e);
            }
        },
        [href, openHttpLink]
    );

    // A bare localhost preview URL → the one-click Preview chip (only in a workspace chat).
    const preview = workspaceCtx && href ? parsePreviewUrl(href) : null;
    if (preview) {
        return <PreviewLinkChip url={preview.url} label={preview.label} className={className} />;
    }

    // Real web links: favicon + short description, Codex-style.
    if (href && (href.startsWith('http://') || href.startsWith('https://'))) {
        return (
            <WebLink href={href} className={className} {...props}>
                {children}
            </WebLink>
        );
    }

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
        const { settings } = useSettings();
        const [citationElements, setCitationElements] = useState<Array<{ index: number; source: WebSearchResultItem; container: HTMLElement }>>([]);
        const rawContent = typeof children === 'string' ? children : '';
        const { content: displayContent, isAnimating } = useSmoothStreamContent(rawContent, isStreaming);
        const animatedFlag = isStreaming || isAnimating;
        const showStreamingEffects = useDelayedAnimated(animatedFlag);
        const renderedChildren = typeof children === 'string' ? displayContent : children;
        const streamdownMode = animatedFlag || showStreamingEffects ? 'streaming' : 'static';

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
            contentRef.current = renderedChildren;

            // Use setTimeout to delay processing slightly to avoid conflicts with Streamdown
            // This allows Streamdown to complete its DOM updates first
            let cancelled = false;
            const timeoutId = setTimeout(() => {
                if (cancelled) return;

                const container = containerRef.current;
                if (!container) return;

                // Check if container has content
                const hasContent = container.textContent && container.textContent.trim().length > 0;
                if (!hasContent && typeof renderedChildren === 'string' && renderedChildren.length > 0) {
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
            // streamdownMode is included because the streaming→static transition re-renders
            // Streamdown (mode prop change), which clobbers the injected citation containers.
            // Re-running here re-applies them onto the now-stable static DOM, so citations
            // become clickable immediately instead of only after a manual refresh/remount.
        }, [citationMap, renderedChildren, searchResults.length, streamdownMode]);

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
            }

            if (!isStreaming && previousContentRef.current !== children) {
                charCounterRef.current = 0;
            }

            previousContentRef.current = children;
        }, [isStreaming, children, settings?.chat.soundEffects]);

        useEffect(() => {
            return () => {
                charCounterRef.current = 0;
            };
        }, []);

        // Merge custom components with AsyncCode for async highlighting
        // Note: isStreaming is passed via StreamingContext to avoid recreating components
        const mergedComponents = useMemo(
            () => ({
                a: ExternalLink,
                code: AsyncCode,
                // Always include word-fade overrides for stable components
                // map; CSS only animates inside .streaming-response.
                ...fadeComponents,
                ...components,
            }),
            [components]
        );

        const [singleDollarTextMath, setSingleDollarTextMath] = useState(settings?.chat.singleDollarTextMath ?? false);
        useEffect(() => {
            setSingleDollarTextMath(settings?.chat.singleDollarTextMath ?? false);
        }, [settings?.chat.singleDollarTextMath]);

        // Manually remove streaming-response class when display animation ends
        // This avoids the flicker caused by key change while ensuring cursor is removed
        useEffect(() => {
            if (!showStreamingEffects && containerRef.current) {
                const streamingEl = containerRef.current.querySelector('.streaming-response');
                if (streamingEl) {
                    streamingEl.classList.remove('streaming-response');
                }
            }
        }, [showStreamingEffects]);

        // Mark blocks that were already rendered at mount time so they skip the
        // streaming fade-in. Without this, switching away from a thread mid-
        // generation and back triggers a full remount: every existing markdown
        // block is a fresh DOM node and the streamingTextReveal animation
        // replays from start. Blocks added later (during ongoing streaming)
        // don't carry the marker and still fade in normally.
        useLayoutEffect(() => {
            const streamingEl = containerRef.current?.querySelector('.streaming-response');
            if (!streamingEl) return;
            for (const child of Array.from(streamingEl.children)) {
                (child as HTMLElement).dataset.preMounted = '';
            }
        }, []);

        const remarkPlugins = useMemo(() => {
            return Object.entries(defaultRemarkPlugins).map(([key, plugin]) => {
                if (key === 'math') {
                    return [remarkMath, { singleDollarTextMath }] as const;
                }
                return withGfmOptions(key, plugin);
            }) as Parameters<typeof Streamdown>[0]['remarkPlugins'];
        }, [singleDollarTextMath]);

        const rehypePlugins = useMemo(() => [...Object.values(defaultRehypePlugins)] as Parameters<typeof Streamdown>[0]['rehypePlugins'], []);

        return (
            <StreamingContext.Provider value={showStreamingEffects}>
                <div ref={containerRef} className="relative">
                    <StreamingErrorBoundary>
                        <Streamdown
                            key={`streamdown-${singleDollarTextMath}`}
                            className={cn('size-full [&>*:first-child]:mt-0 [&>*:last-child]:mb-0', showStreamingEffects && 'streaming-response', className)}
                            components={mergedComponents}
                            remarkPlugins={remarkPlugins}
                            rehypePlugins={rehypePlugins}
                            {...props}
                            mode={streamdownMode}
                        >
                            {renderedChildren}
                        </Streamdown>
                    </StreamingErrorBoundary>
                    {citationElements.map(({ index, source, container }, i) => (
                        <CitationPortal key={`citation-${index}-${i}`} index={index} source={source} container={container} />
                    ))}
                </div>
            </StreamingContext.Provider>
        );
    },
    (prevProps, nextProps) =>
        prevProps.children === nextProps.children && prevProps.isStreaming === nextProps.isStreaming && prevProps.searchResults === nextProps.searchResults
);

ResponseWithCitations.displayName = 'ResponseWithCitations';
