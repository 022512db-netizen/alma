import { useCallback, useState, useMemo, useEffect, useRef } from 'react';
import { cn } from '@/lib/utils';
import type { ChatMessage } from '@/types/chat';
import { ChevronUp, ChevronDown } from 'lucide-react';
import type { TextUIPart } from 'ai';
import twemoji from 'twemoji';

const TWEMOJI_OPTIONS = {
    className: 'twemoji',
    folder: 'svg' as const,
    ext: '.svg',
};

interface ConversationTimelineProps {
    messages: ChatMessage[];
    currentMessageId?: string;
    onMessageClick: (messageId: string) => void;
    className?: string;
    style?: React.CSSProperties;
}

function isTextPart(part: unknown): part is TextUIPart {
    return typeof part === 'object' && part !== null && (part as { type?: string }).type === 'text';
}

function getMessagePreview(message: ChatMessage, maxLength: number = 50): string {
    const parts = message.message.parts || [];
    const textParts = parts.filter(isTextPart);
    const fullText = textParts
        .map(p => p.text)
        .join(' ')
        .trim();

    if (!fullText) {
        return message.message.role === 'assistant' ? 'AI response...' : 'Message';
    }

    if (fullText.length <= maxLength) {
        return fullText;
    }

    return fullText.slice(0, maxLength).trim() + '...';
}

const MIN_MARKER_WIDTH = 8;
const MAX_MARKER_WIDTH = 20;
const MAX_TIMELINE_HEIGHT = 300; // Maximum height in pixels
const MIN_MARKER_SPACING = 4; // Minimum spacing between markers

function getMessageContentLength(message: ChatMessage): number {
    const parts = message.message.parts || [];
    const textParts = parts.filter(isTextPart);
    return textParts.reduce((acc, p) => acc + p.text.length, 0);
}

export function ConversationTimeline({ messages, currentMessageId, onMessageClick, className, style }: ConversationTimelineProps) {
    const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
    const [isHovered, setIsHovered] = useState(false);

    const visibleMessages = useMemo(() => {
        return messages.filter(m => m.message.role === 'user' || m.message.role === 'assistant');
    }, [messages]);

    // Calculate marker widths based on content length
    const markerWidths = useMemo(() => {
        if (visibleMessages.length === 0) return [];

        const contentLengths = visibleMessages.map(getMessageContentLength);
        const maxLen = Math.max(...contentLengths, 1);
        const minLen = Math.min(...contentLengths);

        return contentLengths.map(len => {
            if (maxLen === minLen) return (MIN_MARKER_WIDTH + MAX_MARKER_WIDTH) / 2;
            const ratio = (len - minLen) / (maxLen - minLen);
            return MIN_MARKER_WIDTH + ratio * (MAX_MARKER_WIDTH - MIN_MARKER_WIDTH);
        });
    }, [visibleMessages]);

    const currentIndex = useMemo(() => {
        if (!currentMessageId) return 0;
        const idx = visibleMessages.findIndex(m => m.id === currentMessageId);
        return idx >= 0 ? idx : 0;
    }, [currentMessageId, visibleMessages]);

    // Calculate dynamic marker spacing to fit within max height
    const { totalMarkersHeight, markerSpacing } = useMemo(() => {
        if (visibleMessages.length <= 1) {
            return { totalMarkersHeight: 0, markerSpacing: MIN_MARKER_SPACING };
        }
        const naturalHeight = (visibleMessages.length - 1) * MIN_MARKER_SPACING;
        if (naturalHeight <= MAX_TIMELINE_HEIGHT) {
            // Use minimum spacing if it fits within max height
            return { totalMarkersHeight: naturalHeight, markerSpacing: MIN_MARKER_SPACING };
        }
        // Calculate spacing to fit within max height
        const spacing = MAX_TIMELINE_HEIGHT / (visibleMessages.length - 1);
        return { totalMarkersHeight: MAX_TIMELINE_HEIGHT, markerSpacing: Math.max(spacing, 1) };
    }, [visibleMessages.length]);

    const canGoPrev = currentIndex > 0;
    const canGoNext = currentIndex < visibleMessages.length - 1;

    const handlePrev = useCallback(() => {
        if (canGoPrev) {
            onMessageClick(visibleMessages[currentIndex - 1].id);
        }
    }, [canGoPrev, currentIndex, visibleMessages, onMessageClick]);

    const handleNext = useCallback(() => {
        if (canGoNext) {
            onMessageClick(visibleMessages[currentIndex + 1].id);
        }
    }, [canGoNext, currentIndex, visibleMessages, onMessageClick]);

    const previewRef = useRef<HTMLParagraphElement>(null);
    const previewMessage = hoveredIndex !== null ? visibleMessages[hoveredIndex] : null;

    useEffect(() => {
        if (previewRef.current && previewMessage) {
            twemoji.parse(previewRef.current, TWEMOJI_OPTIONS);
        }
    }, [previewMessage]);

    if (visibleMessages.length === 0) {
        return null;
    }

    const previewY = hoveredIndex !== null ? hoveredIndex * markerSpacing : 0;

    return (
        <div
            className={cn('flex flex-col items-end', className)}
            style={style}
            onMouseEnter={() => setIsHovered(true)}
            onMouseLeave={() => setIsHovered(false)}
        >
            {/* Up arrow - show on hover, disabled at boundary */}
            <div className="h-5 flex items-center justify-end">
                {isHovered && (
                    <button
                        onClick={handlePrev}
                        disabled={!canGoPrev}
                        className="text-muted-foreground/60 hover:text-muted-foreground disabled:opacity-30 disabled:cursor-default"
                    >
                        <ChevronUp className="w-4 h-4 -mr-1" />
                    </button>
                )}
            </div>

            {/* Track with markers */}
            <div className="relative w-6" style={{ height: `${totalMarkersHeight + 8}px` }}>
                {visibleMessages.map((message, index) => {
                    const isCurrent = index === currentIndex;
                    const isMarkerHovered = index === hoveredIndex;
                    const y = index * markerSpacing + 4;
                    const baseWidth = markerWidths[index] || MIN_MARKER_WIDTH;
                    const width = isCurrent || isMarkerHovered ? baseWidth : baseWidth * 0.6;

                    return (
                        <button
                            key={message.id}
                            onClick={() => onMessageClick(message.id)}
                            onMouseEnter={() => setHoveredIndex(index)}
                            onMouseLeave={() => setHoveredIndex(null)}
                            className="absolute left-0 right-0 h-4 flex items-center justify-end"
                            style={{ top: `${y}px`, transform: 'translateY(-50%)' }}
                        >
                            <div
                                className={cn(
                                    'h-[1.5px] transition-all duration-200 ease-out',
                                    isCurrent || isMarkerHovered ? 'bg-foreground/70' : 'bg-muted-foreground/40'
                                )}
                                style={{ width: `${width}px` }}
                            />
                        </button>
                    );
                })}

                {/* Preview bubble */}
                {previewMessage && (
                    <div
                        className="absolute right-full mr-1 flex items-center pointer-events-none"
                        style={{ top: `${previewY + 4}px`, transform: 'translateY(-50%)' }}
                    >
                        <div className="bg-muted dark:bg-zinc-700 rounded-2xl px-3 py-2 shadow-md max-w-[160px]">
                            <p ref={previewRef} className="text-sm text-foreground leading-snug line-clamp-2">
                                {getMessagePreview(previewMessage)}
                            </p>
                        </div>
                        <div className="w-0 h-0 border-t-[5px] border-t-transparent border-b-[5px] border-b-transparent border-l-[5px] border-l-muted dark:border-l-zinc-700 shrink-0" />
                    </div>
                )}
            </div>

            {/* Down arrow - show on hover, disabled at boundary */}
            <div className="h-5 flex items-center justify-end">
                {isHovered && (
                    <button
                        onClick={handleNext}
                        disabled={!canGoNext}
                        className="text-muted-foreground/60 hover:text-muted-foreground disabled:opacity-30 disabled:cursor-default"
                    >
                        <ChevronDown className="w-4 h-4 -mr-1" />
                    </button>
                )}
            </div>
        </div>
    );
}
