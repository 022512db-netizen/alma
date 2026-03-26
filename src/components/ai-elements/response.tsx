'use client';

import { cn } from '@/lib/utils';
import { type ComponentProps, memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Streamdown, defaultRemarkPlugins, defaultRehypePlugins } from 'streamdown';
import { chatSynthManager } from '@/hooks/useChatSynth';
import { useSettings } from '@/hooks/useSettings';
import { ImageContextMenuProvider, useImageContextMenuHandler } from '@/hooks/useImageContextMenu';
import remarkMath from 'remark-math';
import { AsyncCode } from './async-code-block';
import { StreamingContext } from './streaming-context';
import { visit } from 'unist-util-visit';
import type { Root, Element } from 'hast';
import { StreamingErrorBoundary } from '@/components/ErrorBoundary';
import { useSmoothStreamContent, type StreamDebugInfo } from '@/hooks/useSmoothStreamContent';
import { useStreamDebugEnabled } from '@/hooks/useStreamDebugEnabled';

type ResponseProps = ComponentProps<typeof Streamdown> & {
    isStreaming?: boolean;
};

// Special host to mark local file URLs that should bypass rehype-harden
// Using https:// protocol with a special host so rehype-harden allows it
const LOCAL_FILE_HOST = 'alma-local-file.invalid';

// Rehype plugin to convert file:// URLs to a special https format before rehype-harden blocks them
function rehypeLocalFileImages() {
    return (tree: Root) => {
        visit(tree, 'element', (node: Element) => {
            if (node.tagName === 'img' && node.properties?.src) {
                const src = String(node.properties.src);
                // Convert file:// URLs to our special https format
                // file:///W:/path/image.jpg -> https://alma-local-file.invalid/?url=file:///W:/path/image.jpg
                if (src.startsWith('file://')) {
                    node.properties.src = `https://${LOCAL_FILE_HOST}/?url=${encodeURIComponent(src)}`;
                }
            }
        });
    };
}

// Cache for file:// URL to data URL conversions to avoid repeated IPC calls
const fileUrlCache = new Map<string, string>();

// Helper function to extract the original file:// URL from our special format
function extractLocalFileUrl(src: string): string | null {
    try {
        const url = new URL(src);
        if (url.host === LOCAL_FILE_HOST) {
            const fileUrl = url.searchParams.get('url');
            return fileUrl ? decodeURIComponent(fileUrl) : null;
        }
    } catch {
        // Not a valid URL
    }
    return null;
}

// Custom image component that handles local file URLs by converting them to data URLs
const LocalImage = ({ src, alt, className, ...props }: React.ImgHTMLAttributes<HTMLImageElement>) => {
    const [imageSrc, setImageSrc] = useState<string | undefined>(src);
    const [isLoading, setIsLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [originalFileUrl, setOriginalFileUrl] = useState<string | null>(null);
    const contextMenu = useImageContextMenuHandler();

    useEffect(() => {
        if (!src) return;

        // Check if it's our special local file format (converted from file://)
        const fileUrl = extractLocalFileUrl(src);
        if (fileUrl) {
            setOriginalFileUrl(fileUrl);

            // Check cache first
            const cached = fileUrlCache.get(fileUrl);
            if (cached) {
                setImageSrc(cached);
                return;
            }

            setIsLoading(true);
            setError(null);

            window.systemFile
                ?.readAsDataUrl(fileUrl)
                .then(result => {
                    if (result.success && result.dataUrl) {
                        fileUrlCache.set(fileUrl, result.dataUrl);
                        setImageSrc(result.dataUrl);
                    } else {
                        setError(result.error || 'Failed to load image');
                        setImageSrc(undefined);
                    }
                })
                .catch(err => {
                    console.error('Failed to load local image:', err);
                    setError(err.message || 'Failed to load image');
                    setImageSrc(undefined);
                })
                .finally(() => {
                    setIsLoading(false);
                });
        } else if (src.startsWith('file://')) {
            // Direct file:// URL (shouldn't happen with rehype plugin, but handle anyway)
            setOriginalFileUrl(src);

            const cached = fileUrlCache.get(src);
            if (cached) {
                setImageSrc(cached);
                return;
            }

            setIsLoading(true);
            setError(null);

            window.systemFile
                ?.readAsDataUrl(src)
                .then(result => {
                    if (result.success && result.dataUrl) {
                        fileUrlCache.set(src, result.dataUrl);
                        setImageSrc(result.dataUrl);
                    } else {
                        setError(result.error || 'Failed to load image');
                        setImageSrc(undefined);
                    }
                })
                .catch(err => {
                    console.error('Failed to load local image:', err);
                    setError(err.message || 'Failed to load image');
                    setImageSrc(undefined);
                })
                .finally(() => {
                    setIsLoading(false);
                });
        } else {
            // For non-file:// URLs, use as-is
            setOriginalFileUrl(null);
            setImageSrc(src);
        }
    }, [src]);

    const handleContextMenu = useCallback(
        (event: React.MouseEvent<HTMLImageElement>) => {
            if (contextMenu && imageSrc) {
                // Extract filename from originalFileUrl or src
                const filename = originalFileUrl ? originalFileUrl.split('/').pop() : src?.split('/').pop();
                contextMenu.handleImageContextMenu(event, imageSrc, filename);
            }
        },
        [contextMenu, imageSrc, originalFileUrl, src]
    );

    if (isLoading) {
        return (
            <span className={cn('inline-block rounded-md bg-muted animate-pulse', className)} style={{ width: 200, height: 150 }}>
                <span className="sr-only">Loading image...</span>
            </span>
        );
    }

    if (error) {
        return (
            <span className={cn('inline-flex items-center gap-1 rounded-md bg-destructive/10 px-2 py-1 text-sm text-destructive', className)}>
                <span>Failed to load: {originalFileUrl || src}</span>
            </span>
        );
    }

    if (!imageSrc) {
        return null;
    }

    return <img src={imageSrc} alt={alt} className={cn('max-w-full h-auto rounded-md', className)} onContextMenu={handleContextMenu} {...props} />;
};

// Custom link component that opens URLs in the default browser
// Preserves streamdown's default link styles: "wrap-anywhere font-medium text-primary underline"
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

// Combined sparkline chart with multiple series on one axis
const CombinedChart = memo(
    ({ series, height = 60, width = 280 }: { series: { data: number[]; color: string; label: string }[]; height?: number; width?: number }) => {
        const maxLen = Math.max(...series.map(s => s.data.length));
        if (maxLen < 2) return null;
        const globalMax = Math.max(...series.flatMap(s => s.data), 1);

        return (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                <svg width={width} height={height} style={{ background: 'rgba(255,255,255,0.05)', borderRadius: 4 }}>
                    {/* Grid lines */}
                    {[0.25, 0.5, 0.75].map(r => (
                        <line key={r} x1={0} y1={height * r} x2={width} y2={height * r} stroke="rgba(255,255,255,0.06)" strokeDasharray="2,3" />
                    ))}
                    {/* Y-axis max label */}
                    <text x={2} y={10} fill="#555" fontSize={8}>
                        {globalMax}
                    </text>
                    {/* Series */}
                    {series.map(({ data, color, label }) => {
                        if (data.length < 2) return null;
                        const points = data.map((v, i) => `${(i / (maxLen - 1)) * width},${height - (v / globalMax) * (height - 2) - 1}`).join(' ');
                        return <polyline key={label} points={points} fill="none" stroke={color} strokeWidth="1.5" opacity={0.9} />;
                    })}
                </svg>
                {/* Legend */}
                <div style={{ display: 'flex', gap: 10, fontSize: 9 }}>
                    {series.map(({ data, color, label }) => (
                        <span key={label} style={{ color }}>
                            ● {label}: <b>{data.length > 0 ? data[data.length - 1] : 0}</b>
                        </span>
                    ))}
                </div>
            </div>
        );
    }
);
CombinedChart.displayName = 'CombinedChart';

// Debug overlay showing streaming buffer state with actual text and sliding window
const StreamDebugOverlay = memo(({ debug }: { debug: StreamDebugInfo }) => {
    const {
        targetText,
        displayedPoint,
        totalChars,
        bufferChars,
        currentCps,
        arrivalCps,
        streaming,
        phase,
        renderStalls,
        apiStalls,
        cpsHistory,
        tpsHistory,
        bufferHistory,
    } = debug;

    // Show a window of text around the display cursor
    const windowSize = 150;
    const windowStart = Math.max(0, displayedPoint - 30);
    const windowEnd = Math.min(totalChars, windowStart + windowSize);
    const targetChars = [...targetText];
    const windowChars = targetChars.slice(windowStart, windowEnd);

    const phaseColors: Record<string, string> = {
        rendering: '#4ade80',
        waiting: '#facc15',
        flushing: '#60a5fa',
        idle: '#6b7280',
    };

    return createPortal(
        <div
            style={{
                position: 'fixed',
                bottom: 12,
                left: 12,
                width: 560,
                zIndex: 99999,
                background: 'rgba(0,0,0,0.9)',
                color: '#e5e5e5',
                fontFamily: 'ui-monospace, "SF Mono", Monaco, monospace',
                fontSize: 11,
                lineHeight: 1.5,
                borderRadius: 8,
                padding: '8px 12px',
                pointerEvents: 'none',
                maxHeight: 360,
                overflow: 'hidden',
            }}
        >
            {/* Stats bar */}
            <div style={{ display: 'flex', gap: 14, marginBottom: 6, flexWrap: 'wrap' }}>
                <span>
                    Phase: <b style={{ color: phaseColors[phase] || '#fff' }}>{phase}</b>
                </span>
                <span>
                    CPS: <b>{currentCps}</b> (arrival: {arrivalCps})
                </span>
                <span>
                    Displayed: <b>{displayedPoint}</b> / Total: <b>{totalChars}</b>
                </span>
                <span>
                    Buffer: <b style={{ color: bufferChars > 20 ? '#4ade80' : '#facc15' }}>{bufferChars}</b>
                </span>
                <span>{streaming ? '🔴 Streaming' : '⚪ Ended'}</span>
                <span>
                    Render stalls: <b style={{ color: renderStalls === 0 ? '#4ade80' : renderStalls <= 2 ? '#facc15' : '#ef4444' }}>{renderStalls}</b>
                </span>
                <span style={{ color: '#888' }}>API stalls: {apiStalls}</span>
            </div>
            {/* Combined chart: render CPS vs API TPS vs buffer depth */}
            <CombinedChart
                series={[
                    { data: tpsHistory, color: '#60a5fa', label: 'API TPS' },
                    { data: cpsHistory, color: '#4ade80', label: 'Render CPS' },
                    { data: bufferHistory, color: '#facc15', label: 'Buffer' },
                ]}
            />
            {/* Text window: gray=displayed, GREEN cursor, yellow=buffered */}
            <div
                style={{
                    whiteSpace: 'pre-wrap',
                    wordBreak: 'break-all',
                    lineHeight: 1.6,
                    maxHeight: 110,
                    overflow: 'hidden',
                }}
            >
                {windowStart > 0 && <span style={{ color: '#555' }}>…</span>}
                {windowChars.map((char, i) => {
                    const globalIdx = windowStart + i;
                    let bg = 'transparent';
                    let color: string;
                    if (globalIdx < displayedPoint) {
                        color = '#6b7280'; // already displayed
                    } else {
                        color = '#facc15'; // buffered, not yet displayed
                        bg = 'rgba(250,204,21,0.1)';
                    }
                    if (globalIdx === displayedPoint) {
                        bg = '#4ade80';
                        color = '#000';
                    }
                    return (
                        <span key={i} style={{ color, backgroundColor: bg }}>
                            {char === '\n' ? '↵\n' : char}
                        </span>
                    );
                })}
                {windowEnd < totalChars && <span style={{ color: '#555' }}>…</span>}
            </div>
            <div style={{ display: 'flex', gap: 12, marginTop: 4, fontSize: 10, color: '#888' }}>
                <span>
                    <span style={{ backgroundColor: '#4ade80', color: '#000', padding: '0 3px', borderRadius: 2 }}>█</span> cursor
                </span>
                <span style={{ color: '#facc15' }}>■ buffered</span>
                <span style={{ color: '#6b7280' }}>■ displayed</span>
            </div>
        </div>,
        document.body
    );
});
StreamDebugOverlay.displayName = 'StreamDebugOverlay';

export const Response = memo(
    ({ className, isStreaming = false, components, ...props }: ResponseProps) => {
        const containerRef = useRef<HTMLDivElement>(null);
        const charCounterRef = useRef(0);
        const lastCursorPosRef = useRef<{ left: number; top: number } | null>(null);
        const { settings } = useSettings();

        // Smooth streaming: render at 75% of arrival rate so buffer always stays healthy.
        // When turn ends, flush remaining at high speed.
        const rawContent = typeof props.children === 'string' ? props.children : '';
        const { content: displayContent, debug: streamDebug } = useSmoothStreamContent(rawContent, isStreaming);

        // Create trail element for comet effect (same as prompt-input)
        const createTrailElement = useCallback((fromLeft: number, toLeft: number, top: number) => {
            const container = containerRef.current;
            if (!container) return;

            const trail = document.createElement('div');
            const movingRight = toLeft > fromLeft;
            // Add a small offset to make the trail end closer to the cursor
            const adjustedToLeft = movingRight ? toLeft + 8 : toLeft - 8;
            const width = Math.abs(adjustedToLeft - fromLeft);

            trail.className = `streaming-cursor-trail ${movingRight ? 'moving-right' : 'moving-left'}`;
            trail.style.left = `${Math.min(fromLeft, adjustedToLeft)}px`;
            trail.style.top = `${top}px`;
            trail.style.width = `${width}px`;
            container.appendChild(trail);

            // Remove trail element after animation completes
            trail.addEventListener('animationend', () => {
                trail.remove();
            });
        }, []);

        // Get cursor position by finding the last text node and measuring it
        const getCursorPosition = useCallback(() => {
            const container = containerRef.current;
            if (!container) return null;

            const streamingEl = container.querySelector('.streaming-response');
            if (!streamingEl) return null;

            // Walk through all text nodes in the streaming element to find the last one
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
                // No text node, use last element's bounding rect
                const lastChild = streamingEl.lastElementChild;
                if (!lastChild) return null;
                const rect = lastChild.getBoundingClientRect();
                return {
                    left: rect.right - containerRect.left,
                    top: rect.top - containerRect.top + rect.height / 2,
                };
            }

            // Create a range at the end of the last text node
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

                // Fallback: use getBoundingClientRect on range
                const boundingRect = range.getBoundingClientRect();
                if (boundingRect.width > 0 || boundingRect.height > 0) {
                    return {
                        left: boundingRect.right - containerRect.left,
                        top: boundingRect.top - containerRect.top + boundingRect.height / 2,
                    };
                }
            } catch {
                // Range operations can fail in some edge cases
            }

            // Last fallback: use parent element's position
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

        // Track content changes and create comet trail.
        // IMPORTANT: This effect must NOT depend on displayContent (which changes every frame
        // from the smoother). Instead it depends on props.children (raw delta arrivals, ~10-20/sec).
        // getCursorPosition() calls getBoundingClientRect/TreeWalker which force synchronous
        // layout reflow — doing this 60x/sec would be the #1 source of rendering jank.
        const previousRawContentRef = useRef(rawContent);
        useEffect(() => {
            const currentContent = rawContent;
            const previousContent = previousRawContentRef.current;
            const contentChanged = currentContent !== previousContent;
            const contentIncreased = currentContent.length > previousContent.length;

            if (isStreaming && contentChanged && contentIncreased) {
                const soundConfig = settings?.chat.soundEffects;
                if (soundConfig?.enabled && soundConfig.synthPreset !== 'off') {
                    // Calculate number of new characters
                    const newCharsCount = currentContent.length - previousContent.length;

                    // Play a note every 2 characters (like ryos)
                    for (let i = 0; i < newCharsCount; i++) {
                        charCounterRef.current++;
                        if (charCounterRef.current % 2 === 0) {
                            chatSynthManager.playNote();
                        }
                    }
                }

                // Get position before DOM updates for trail start point
                const lastPos = lastCursorPosRef.current;

                // Wait for DOM to update, then get new position and create trail
                // Use double requestAnimationFrame to ensure DOM is fully updated
                requestAnimationFrame(() => {
                    requestAnimationFrame(() => {
                        const newPos = getCursorPosition();
                        if (newPos) {
                            if (lastPos) {
                                // Only create trail if on same line (similar top position) and moved horizontally
                                if (Math.abs(lastPos.top - newPos.top) < 5 && Math.abs(lastPos.left - newPos.left) > 2) {
                                    createTrailElement(lastPos.left, newPos.left, newPos.top);
                                }
                            }
                            lastCursorPosRef.current = newPos;
                        }
                    });
                });
            }

            // Reset counter when streaming stops
            if (!isStreaming && previousRawContentRef.current !== rawContent) {
                charCounterRef.current = 0;
                lastCursorPosRef.current = null;
            }

            previousRawContentRef.current = rawContent;
        }, [isStreaming, rawContent, settings?.chat.soundEffects, getCursorPosition, createTrailElement]);

        // Reset counter on unmount
        useEffect(() => {
            return () => {
                charCounterRef.current = 0;
            };
        }, []);

        // Merge custom components with the ExternalLink component, AsyncCode, and LocalImage
        // AsyncCode uses async highlighting to prevent UI blocking with large code blocks
        // LocalImage handles file:// URLs by converting them to data URLs via IPC
        // Note: isStreaming is passed via StreamingContext to avoid recreating components
        const mergedComponents = useMemo(
            () => ({
                a: ExternalLink,
                code: AsyncCode,
                img: LocalImage,
                ...components,
            }),
            [components]
        );

        // Track singleDollarTextMath with local state to ensure re-render when settings change
        const [singleDollarTextMath, setSingleDollarTextMath] = useState(settings?.chat.singleDollarTextMath ?? false);
        useEffect(() => {
            setSingleDollarTextMath(settings?.chat.singleDollarTextMath ?? false);
        }, [settings?.chat.singleDollarTextMath]);

        // Build remarkPlugins with singleDollarTextMath setting
        const remarkPlugins = useMemo(() => {
            // Replace the default math plugin with our configured version
            return Object.entries(defaultRemarkPlugins).map(([key, plugin]) => {
                if (key === 'math') {
                    return [remarkMath, { singleDollarTextMath }] as const;
                }
                return plugin;
            }) as Parameters<typeof Streamdown>[0]['remarkPlugins'];
        }, [singleDollarTextMath]);

        // Build rehypePlugins with our local file handler before rehype-harden
        const rehypePlugins = useMemo(() => {
            // Insert our plugin at the beginning so it runs before rehype-harden
            // This converts file:// URLs to our special format that won't be blocked
            return [rehypeLocalFileImages, ...Object.values(defaultRehypePlugins)] as Parameters<typeof Streamdown>[0]['rehypePlugins'];
        }, []);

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

        // Debug overlay: show streaming buffer state with actual text
        const debugEnabled = useStreamDebugEnabled();
        const showDebug = debugEnabled && (isStreaming || streamDebug.phase !== 'idle');

        return (
            <StreamingContext.Provider value={isStreaming}>
                <ImageContextMenuProvider>
                    <div ref={containerRef} className="relative">
                        <StreamingErrorBoundary>
                            <Streamdown
                                key={`streamdown-${singleDollarTextMath}`}
                                className={cn('size-full [&>*:first-child]:mt-0 [&>*:last-child]:mb-0', isStreaming && 'streaming-response', className)}
                                components={mergedComponents}
                                remarkPlugins={remarkPlugins}
                                rehypePlugins={rehypePlugins}
                                // streaming mode: block-level memoization (only last block re-renders)
                                // static mode was causing full reparse on every char — that was the real jank source
                                {...props}
                                children={displayContent}
                            />
                        </StreamingErrorBoundary>
                        {showDebug && <StreamDebugOverlay debug={streamDebug} />}
                    </div>
                </ImageContextMenuProvider>
            </StreamingContext.Provider>
        );
    },
    (prevProps, nextProps) => prevProps.children === nextProps.children && prevProps.isStreaming === nextProps.isStreaming
);

Response.displayName = 'Response';
