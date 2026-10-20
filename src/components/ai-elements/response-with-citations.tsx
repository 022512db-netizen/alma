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
import { StreamingErrorBoundary } from '@/components/ErrorBoundary';
import { useDelayedAnimated } from '@/hooks/useDelayedAnimated';
import { useSmoothStreamContent } from '@/hooks/useSmoothStreamContent';
import { fadeComponents } from './fadeText';
import { withGfmOptions } from '@/lib/markdownGfm';
import { CITATION_TAG, rehypeCitations } from '@/lib/rehypeCitations';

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

export const ResponseWithCitations = memo(
    ({ className, isStreaming = false, searchResults = [], components, children, ...props }: ResponseWithCitationsProps) => {
        const containerRef = useRef<HTMLDivElement>(null);
        const previousContentRef = useRef(children);
        const charCounterRef = useRef(0);
        const { settings } = useSettings();
        const rawContent = typeof children === 'string' ? children : '';
        const { content: displayContent, isAnimating } = useSmoothStreamContent(rawContent, isStreaming);
        const animatedFlag = isStreaming || isAnimating;
        const showStreamingEffects = useDelayedAnimated(animatedFlag);
        const renderedChildren = typeof children === 'string' ? displayContent : children;
        const streamdownMode = animatedFlag || showStreamingEffects ? 'streaming' : 'static';

        // Create citation map from search results
        const citationMap = useMemo(() => createCitationMap(searchResults), [searchResults]);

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
                // Citation markers become <alma-citation> in the hast tree (rehypeCitations), so
                // React owns the popover; never split Streamdown's text nodes after commit.
                [CITATION_TAG]: ({ 'data-citation-index': index }: { 'data-citation-index'?: string }) => {
                    const source = citationMap.get(Number(index));
                    return source ? <CitationPopover index={Number(index)} source={source} /> : null;
                },
                ...components,
            }),
            [components, citationMap]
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

        const rehypePlugins = useMemo(
            () =>
                [...Object.values(defaultRehypePlugins), [rehypeCitations, { indices: new Set(citationMap.keys()) }]] as Parameters<
                    typeof Streamdown
                >[0]['rehypePlugins'],
            [citationMap]
        );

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
                </div>
            </StreamingContext.Provider>
        );
    },
    (prevProps, nextProps) =>
        prevProps.children === nextProps.children && prevProps.isStreaming === nextProps.isStreaming && prevProps.searchResults === nextProps.searchResults
);

ResponseWithCitations.displayName = 'ResponseWithCitations';
