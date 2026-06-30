import { useCallback, useState, useMemo, useEffect, useRef } from 'react';
import { cn } from '@/lib/utils';
import type { ChatMessage } from '@/types/chat';
import { ChevronUp, ChevronDown, User, Bot } from 'lucide-react';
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

function getMessagePreview(message: ChatMessage, maxLength: number = 90): string {
    const parts = message.message.parts || [];
    const textParts = parts.filter(isTextPart);
    const fullText = textParts
        .map(p => p.text)
        .join(' ')
        .trim();

    if (!fullText) {
        return message.message.role === 'assistant' ? 'AI response…' : 'Message';
    }

    if (fullText.length <= maxLength) {
        return fullText;
    }

    return fullText.slice(0, maxLength).trim() + '…';
}

const MIN_MARKER_WIDTH = 8;
const MAX_MARKER_WIDTH = 20;
const MAX_TIMELINE_HEIGHT = 300; // Maximum height in pixels
const MIN_MARKER_SPACING = 4; // Minimum spacing between markers
const CLOSE_DELAY = 140; // ms grace period so crossing the gap to the panel doesn't close it

function getMessageContentLength(message: ChatMessage): number {
    const parts = message.message.parts || [];
    const textParts = parts.filter(isTextPart);
    return textParts.reduce((acc, p) => acc + p.text.length, 0);
}

export function ConversationTimeline({ messages, currentMessageId, onMessageClick, className, style }: ConversationTimelineProps) {
    const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
    const [isHovered, setIsHovered] = useState(false);

    const listRef = useRef<HTMLDivElement>(null);
    const rowRefs = useRef<(HTMLButtonElement | null)[]>([]);
    const closeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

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

    const open = useCallback(() => {
        if (closeTimer.current) {
            clearTimeout(closeTimer.current);
            closeTimer.current = null;
        }
        setIsHovered(true);
    }, []);

    const close = useCallback(() => {
        if (closeTimer.current) clearTimeout(closeTimer.current);
        closeTimer.current = setTimeout(() => {
            setIsHovered(false);
            setHoveredIndex(null);
        }, CLOSE_DELAY);
    }, []);

    // Clean up any pending close timer on unmount
    useEffect(
        () => () => {
            if (closeTimer.current) clearTimeout(closeTimer.current);
        },
        []
    );

    // Render twemoji inside the expanded list once it's open / changes
    useEffect(() => {
        if (isHovered && listRef.current) {
            twemoji.parse(listRef.current, TWEMOJI_OPTIONS);
        }
    }, [isHovered, visibleMessages]);

    // When the panel opens, bring the current message's row into view
    useEffect(() => {
        if (isHovered) {
            rowRefs.current[currentIndex]?.scrollIntoView({ block: 'nearest' });
        }
    }, [isHovered, currentIndex]);

    // Hovering a marker scrolls its corresponding row into view
    useEffect(() => {
        if (isHovered && hoveredIndex !== null) {
            rowRefs.current[hoveredIndex]?.scrollIntoView({ block: 'nearest' });
        }
    }, [hoveredIndex, isHovered]);

    if (visibleMessages.length === 0) {
        return null;
    }

    return (
        <div className={cn('flex flex-col items-end', className)} style={style} onMouseEnter={open} onMouseLeave={close}>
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

                {/* Expanded message list - appears on hover, anchored to the left of the track */}
                {isHovered && (
                    <div
                        ref={listRef}
                        onMouseEnter={open}
                        onMouseLeave={close}
                        className="absolute right-full top-1/2 mr-1.5 -translate-y-1/2 flex max-h-[70vh] w-72 flex-col gap-0.5 overflow-y-auto rounded-xl border border-border bg-popover/95 p-1.5 shadow-lg backdrop-blur-sm"
                    >
                        {visibleMessages.map((message, index) => {
                            const isCurrent = index === currentIndex;
                            const isRowHovered = index === hoveredIndex;
                            const isUser = message.message.role === 'user';

                            return (
                                <button
                                    key={message.id}
                                    ref={el => {
                                        rowRefs.current[index] = el;
                                    }}
                                    onClick={() => onMessageClick(message.id)}
                                    onMouseEnter={() => setHoveredIndex(index)}
                                    className={cn(
                                        'flex w-full items-start gap-2 rounded-lg px-2 py-1.5 text-left transition-colors',
                                        isCurrent ? 'bg-muted' : isRowHovered ? 'bg-muted/60' : 'hover:bg-muted/60'
                                    )}
                                >
                                    <span
                                        className={cn(
                                            'mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full',
                                            isUser ? 'bg-primary/15 text-primary' : 'bg-muted-foreground/15 text-muted-foreground'
                                        )}
                                    >
                                        {isUser ? <User className="h-3 w-3" /> : <Bot className="h-3 w-3" />}
                                    </span>
                                    <span className="min-w-0 flex-1 text-left">
                                        <span className="line-clamp-2 text-left text-[13px] leading-snug text-foreground">{getMessagePreview(message)}</span>
                                    </span>
                                </button>
                            );
                        })}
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
