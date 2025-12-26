'use client';

import { cn } from '@/lib/utils';
import { type ComponentProps, memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Streamdown, defaultRemarkPlugins } from 'streamdown';
import { chatSynthManager } from '@/hooks/useChatSynth';
import { useSettings } from '@/hooks/useSettings';
import remarkMath from 'remark-math';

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
        console.log(`[Response] Skipping syntax highlight for large code block (${content.length} chars, lang: ${language})`);
        return '```\n' + content + '```';
    });
}

type ResponseProps = ComponentProps<typeof Streamdown> & {
    isStreaming?: boolean;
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

export const Response = memo(
    ({ className, isStreaming = false, components, children, ...props }: ResponseProps) => {
        const containerRef = useRef<HTMLDivElement>(null);
        const previousContentRef = useRef(children);

        // Preprocess markdown to skip syntax highlighting for large code blocks
        const processedChildren = useMemo(() => {
            if (typeof children === 'string') {
                return preprocessMarkdownForLargeCodeBlocks(children);
            }
            return children;
        }, [children]);
        const charCounterRef = useRef(0);
        const lastCursorPosRef = useRef<{ left: number; top: number } | null>(null);
        const { settings } = useSettings();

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

        // Track content changes and create comet trail
        useEffect(() => {
            const currentContent = typeof children === 'string' ? children : '';
            const previousContent = typeof previousContentRef.current === 'string' ? previousContentRef.current : '';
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
            if (!isStreaming && previousContentRef.current !== children) {
                charCounterRef.current = 0;
                lastCursorPosRef.current = null;
            }

            previousContentRef.current = children;
        }, [isStreaming, children, settings?.chat.soundEffects, getCursorPosition, createTrailElement]);

        // Reset counter on unmount
        useEffect(() => {
            return () => {
                charCounterRef.current = 0;
            };
        }, []);

        // Merge custom components with the ExternalLink component
        const mergedComponents = {
            a: ExternalLink,
            ...components,
        };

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
            </div>
        );
    },
    (prevProps, nextProps) => prevProps.children === nextProps.children && prevProps.isStreaming === nextProps.isStreaming
);

Response.displayName = 'Response';
