'use client';

import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Badge } from '@/components/ui/badge';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { cn } from '@/lib/utils';
import type { ToolUIPart } from 'ai';
import { CheckCircleIcon, ChevronDownIcon, CircleIcon, ClockIcon, PlayIcon, WrenchIcon, XCircleIcon, BotIcon, Loader2Icon } from 'lucide-react';
import type { SubagentMessage } from '@/types/streaming';
import { Response } from './response';
import { useReducedMotion } from 'framer-motion';

interface TaskToolBlockProps {
    part: ToolUIPart;
    subagentMessage?: SubagentMessage;
    durationLabel?: string;
}

type ToolState = ToolUIPart['state'];

const getStatusBadge = (status: ToolState, isStreaming?: boolean) => {
    const labels: Record<ToolState, string> = {
        'input-streaming': 'Pending',
        'input-available': 'Running',
        'output-available': 'Completed',
        'output-error': 'Error',
        'output-denied': 'Denied',
        'approval-requested': 'Approval Requested',
        'approval-responded': 'Approval Responded',
    };

    const icons: Record<ToolState, React.ReactNode> = {
        'input-streaming': <CircleIcon className="size-4" />,
        'input-available': isStreaming ? <PlayIcon className="size-4 animate-pulse" /> : <ClockIcon className="size-4 animate-pulse" />,
        'output-available': <CheckCircleIcon className="size-4 text-green-600" />,
        'output-error': <XCircleIcon className="size-4 text-red-600" />,
        'output-denied': <XCircleIcon className="size-4 text-red-600" />,
        'approval-requested': <ClockIcon className="size-4" />,
        'approval-responded': <CheckCircleIcon className="size-4" />,
    };

    const label = isStreaming ? 'Streaming' : labels[status];

    return (
        <Badge className="rounded-full text-xs flex items-center gap-1" variant="secondary">
            {icons[status]}
            {label}
        </Badge>
    );
};

// Extract description from Task tool input
const getTaskDescription = (input: unknown): string => {
    if (typeof input === 'object' && input !== null) {
        const inputObj = input as Record<string, unknown>;
        if (typeof inputObj.description === 'string') {
            return inputObj.description;
        }
    }
    return 'Task';
};

// Extract result from Task tool output
const getTaskResult = (output: unknown): string | null => {
    if (typeof output === 'object' && output !== null) {
        const outputObj = output as Record<string, unknown>;
        if (typeof outputObj.result === 'string' && outputObj.result) {
            return outputObj.result;
        }
        if (typeof outputObj.message === 'string') {
            return outputObj.message;
        }
    }
    return null;
};

// Extract tool name from part type (e.g., "tool-Read" -> "Read")
const extractToolName = (partType: string): string => {
    if (partType.startsWith('tool-')) {
        return partType.replace(/^tool-/, '');
    }
    return partType;
};

// Get a concise summary of tool input based on tool type
const getToolInputSummary = (toolName: string, input?: Record<string, unknown>): string | undefined => {
    if (!input) return undefined;

    switch (toolName) {
        case 'Grep':
            return input.pattern as string | undefined;
        case 'Glob':
            return input.pattern as string | undefined;
        case 'Read':
            return formatPath(input.file_path as string | undefined);
        case 'Edit':
        case 'Write':
            return formatPath(input.file_path as string | undefined);
        case 'WebFetch':
            return formatUrl(input.url as string | undefined);
        case 'WebSearch':
            return input.query as string | undefined;
        case 'Bash':
            return truncateText(input.command as string | undefined, 50);
        case 'Task':
            return input.description as string | undefined;
        default:
            // Try common field names
            return (input.path || input.file_path || input.pattern || input.query || input.url) as string | undefined;
    }
};

// Format file path to show only filename or last part
const formatPath = (path?: string): string | undefined => {
    if (!path) return undefined;
    const parts = path.split('/');
    return parts[parts.length - 1] || path;
};

// Format URL to show domain
const formatUrl = (url?: string): string | undefined => {
    if (!url) return undefined;
    try {
        const parsed = new URL(url);
        return parsed.hostname + (parsed.pathname !== '/' ? parsed.pathname.slice(0, 30) : '');
    } catch {
        return truncateText(url, 40);
    }
};

// Truncate text with ellipsis
const truncateText = (text?: string, maxLen = 40): string | undefined => {
    if (!text) return undefined;
    return text.length > maxLen ? text.slice(0, maxLen) + '…' : text;
};

// Get icon for tool state
const getToolStateIcon = (state: string) => {
    switch (state) {
        case 'output-available':
            return <CheckCircleIcon className="size-3.5 text-green-600" />;
        case 'output-error':
        case 'output-denied':
            return <XCircleIcon className="size-3.5 text-red-600" />;
        case 'input-streaming':
            return <Loader2Icon className="size-3.5 animate-spin text-muted-foreground" />;
        case 'input-available':
            return <Loader2Icon className="size-3.5 animate-spin text-primary" />;
        default:
            return <CircleIcon className="size-3.5 text-muted-foreground" />;
    }
};

// Render a single tool part inline
const ToolPartInline = memo(function ToolPartInline({
    part,
    isStreaming,
}: {
    part: { type: string; state?: string; toolCallId?: string; input?: Record<string, unknown> };
    isStreaming: boolean;
}) {
    let state = part.state || 'input-streaming';

    // When subagent is done streaming, treat incomplete tool states as completed
    if (!isStreaming && (state === 'input-streaming' || state === 'input-available')) {
        state = 'output-available';
    }

    const toolName = extractToolName(part.type);
    const summary = getToolInputSummary(toolName, part.input);

    return (
        <div className="flex items-center gap-2 text-sm py-1.5 px-2.5 rounded-md bg-muted/30">
            <div className="shrink-0">{getToolStateIcon(state)}</div>
            <span className="font-mono text-xs font-medium shrink-0">{toolName}</span>
            {summary && (
                <span className="text-xs text-muted-foreground truncate min-w-0 flex-1" title={summary}>
                    {summary}
                </span>
            )}
            <span
                className={cn(
                    'text-xs shrink-0 ml-auto',
                    state === 'output-available' ? 'text-green-600' : state === 'output-error' ? 'text-red-600' : 'text-muted-foreground'
                )}
            >
                {state === 'output-available' ? '✓' : state === 'output-error' ? '✗' : state === 'input-available' ? '…' : '○'}
            </span>
        </div>
    );
});

export const TaskToolBlock = memo(function TaskToolBlock({ part, subagentMessage, durationLabel }: TaskToolBlockProps) {
    const isStreaming = subagentMessage?.isStreaming ?? false;
    const [isOpen, setIsOpen] = useState(false);
    // Track whether the user explicitly collapsed — once collapsed, don't auto-expand
    const userCollapsedRef = useRef(false);
    const prefersReducedMotion = useReducedMotion();
    const heightWrapperRef = useRef<HTMLDivElement>(null);
    const measuredContentRef = useRef<HTMLDivElement>(null);
    const lastContentHeightRef = useRef<number | null>(null);
    const animationFrameRef = useRef<number | null>(null);
    const cleanupTimerRef = useRef<number | null>(null);

    // Auto-expand when streaming starts or when there are parts,
    // but only if the user hasn't explicitly collapsed the card
    useEffect(() => {
        if (userCollapsedRef.current) return;
        if (isStreaming || (subagentMessage?.message?.parts && subagentMessage.message.parts.length > 0)) {
            setIsOpen(true);
        }
    }, [isStreaming, subagentMessage?.message?.parts]);

    // Reset the user-collapsed flag when streaming ends, so a new
    // streaming session on the same task can auto-expand again
    useEffect(() => {
        if (!isStreaming) {
            userCollapsedRef.current = false;
        }
    }, [isStreaming]);

    const handleOpenChange = useCallback((open: boolean) => {
        if (!open) {
            userCollapsedRef.current = true;
        }
        setIsOpen(open);
    }, []);

    const description = useMemo(() => getTaskDescription(part.input), [part.input]);
    const result = useMemo(() => getTaskResult(part.output), [part.output]);

    // Count tool calls for badge
    const subagentToolCount = useMemo(() => {
        if (!subagentMessage?.message?.parts) return 0;
        return subagentMessage.message.parts.filter(p => p.type.startsWith('tool-')).length;
    }, [subagentMessage?.message?.parts]);

    const clearHeightAnimation = useCallback(() => {
        if (animationFrameRef.current !== null) {
            window.cancelAnimationFrame(animationFrameRef.current);
            animationFrameRef.current = null;
        }
        if (cleanupTimerRef.current !== null) {
            window.clearTimeout(cleanupTimerRef.current);
            cleanupTimerRef.current = null;
        }

        const heightWrapper = heightWrapperRef.current;
        if (!heightWrapper) return;
        heightWrapper.style.height = '';
        heightWrapper.style.transition = '';
        heightWrapper.style.overflow = '';
    }, []);

    useLayoutEffect(() => {
        const heightWrapper = heightWrapperRef.current;
        const measuredContent = measuredContentRef.current;
        if (!heightWrapper || !measuredContent) return;

        lastContentHeightRef.current = Math.round(measuredContent.getBoundingClientRect().height);

        if (!isOpen || prefersReducedMotion) {
            clearHeightAnimation();
            return;
        }

        const observer = new ResizeObserver(entries => {
            const entry = entries[0];
            if (!entry) return;

            const nextHeight = Math.round(entry.contentRect.height);
            const previousHeight = lastContentHeightRef.current ?? nextHeight;
            lastContentHeightRef.current = nextHeight;

            if (Math.abs(nextHeight - previousHeight) < 2) {
                return;
            }

            const fromHeight = heightWrapper.style.height ? Math.round(heightWrapper.getBoundingClientRect().height) : previousHeight;
            if (Math.abs(nextHeight - fromHeight) < 2) {
                return;
            }

            if (cleanupTimerRef.current !== null) {
                window.clearTimeout(cleanupTimerRef.current);
                cleanupTimerRef.current = null;
            }
            if (animationFrameRef.current !== null) {
                window.cancelAnimationFrame(animationFrameRef.current);
                animationFrameRef.current = null;
            }

            heightWrapper.style.transition = 'none';
            heightWrapper.style.height = `${fromHeight}px`;
            heightWrapper.style.overflow = 'hidden';
            heightWrapper.getBoundingClientRect();

            animationFrameRef.current = window.requestAnimationFrame(() => {
                heightWrapper.style.transition = 'height 260ms cubic-bezier(0.22, 1, 0.36, 1)';
                heightWrapper.style.height = `${nextHeight}px`;
                animationFrameRef.current = null;
            });

            cleanupTimerRef.current = window.setTimeout(() => {
                clearHeightAnimation();
            }, 300);
        });

        observer.observe(measuredContent);

        return () => {
            observer.disconnect();
            clearHeightAnimation();
        };
    }, [clearHeightAnimation, isOpen, prefersReducedMotion]);

    // Render parts in original order
    const renderParts = () => {
        if (!subagentMessage?.message?.parts || subagentMessage.message.parts.length === 0) {
            return null;
        }

        return subagentMessage.message.parts.map((p, idx) => {
            // Text part
            if (p.type === 'text') {
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                const text = (p as any).text;
                if (!text) return null;
                return (
                    <div key={`text-${idx}`} className="text-sm">
                        <Response>{text}</Response>
                    </div>
                );
            }

            // Tool part
            if (p.type.startsWith('tool-')) {
                const toolPart = p as { type: string; state?: string; toolCallId?: string; input?: Record<string, unknown> };
                return <ToolPartInline key={toolPart.toolCallId || `tool-${idx}`} part={toolPart} isStreaming={isStreaming} />;
            }

            // Reasoning part (if any)
            if (p.type === 'reasoning') {
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                const text = (p as any).text;
                if (!text) return null;
                return (
                    <div key={`reasoning-${idx}`} className="text-sm text-muted-foreground italic border-l-2 border-muted pl-3">
                        {text}
                    </div>
                );
            }

            return null;
        });
    };

    return (
        <div className="my-3 w-full max-w-xl rounded-md border">
            <Collapsible open={isOpen} onOpenChange={handleOpenChange}>
                <CollapsibleTrigger className="flex w-full items-start justify-between gap-4 p-3">
                    <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 min-w-0">
                        <div className="flex items-center gap-2 min-w-0">
                            <BotIcon className="size-4 shrink-0 text-muted-foreground" />
                            <span className="font-medium text-sm break-all">{description}</span>
                        </div>
                        <div className="flex items-center gap-2 shrink-0">
                            {getStatusBadge(part.state, isStreaming)}
                            {subagentToolCount > 0 && (
                                <Badge variant="outline" className="text-xs">
                                    <WrenchIcon className="size-3 mr-1" />
                                    {subagentToolCount} tool{subagentToolCount > 1 ? 's' : ''}
                                </Badge>
                            )}
                            {durationLabel && (
                                <div className="flex items-center gap-1 text-xs text-muted-foreground font-mono">
                                    <ClockIcon className="size-3.5 shrink-0" />
                                    <span className="whitespace-nowrap">{durationLabel}</span>
                                </div>
                            )}
                        </div>
                    </div>
                    <ChevronDownIcon className={cn('size-4 shrink-0 text-muted-foreground transition-transform mt-0.5', isOpen && 'rotate-180')} />
                </CollapsibleTrigger>

                <div ref={heightWrapperRef}>
                    <CollapsibleContent className="border-t">
                        <div ref={measuredContentRef}>
                            <div className="p-4 space-y-2">
                                {/* Render parts in original order (text and tools interleaved) */}
                                {renderParts()}

                                {/* Final result */}
                                {result && part.state === 'output-available' && (
                                    <div className="space-y-2 pt-2 border-t mt-3">
                                        <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">Result</h4>
                                        <div className="rounded-md border border-muted bg-muted/40 p-3 text-sm">
                                            <Response>{result}</Response>
                                        </div>
                                    </div>
                                )}

                                {/* Error output */}
                                {part.state === 'output-error' && part.errorText && (
                                    <div className="space-y-2 pt-2 border-t mt-3">
                                        <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">Error</h4>
                                        <div className="rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive">
                                            {part.errorText}
                                        </div>
                                    </div>
                                )}
                            </div>
                        </div>
                    </CollapsibleContent>
                </div>
            </Collapsible>
        </div>
    );
});

export default TaskToolBlock;
