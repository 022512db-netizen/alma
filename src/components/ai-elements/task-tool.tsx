'use client';

import { memo, useEffect, useMemo, useState } from 'react';
import { Badge } from '@/components/ui/badge';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { cn } from '@/lib/utils';
import type { ToolUIPart } from 'ai';
import {
    CheckCircleIcon,
    ChevronDownIcon,
    ChevronRightIcon,
    CircleIcon,
    ClockIcon,
    PlayIcon,
    WrenchIcon,
    XCircleIcon,
    BotIcon,
    Loader2Icon,
} from 'lucide-react';
import type { SubagentMessage } from '@/types/streaming';
import { Response } from './response';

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

// Type for subagent tool part
interface SubagentToolPart {
    type: string;
    toolName: string;
    state: string;
    toolCallId?: string;
    input?: Record<string, unknown>;
    summary?: string; // Key parameter summary
}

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

export const TaskToolBlock = memo(function TaskToolBlock({ part, subagentMessage, durationLabel }: TaskToolBlockProps) {
    const isStreaming = subagentMessage?.isStreaming ?? false;
    const [isOpen, setIsOpen] = useState(false);
    const [showSubagentDetails, setShowSubagentDetails] = useState(false);

    // Auto-expand when streaming starts or when there are tool calls
    useEffect(() => {
        if (isStreaming || (subagentMessage?.message?.parts && subagentMessage.message.parts.some(p => p.type.startsWith('tool-')))) {
            setIsOpen(true);
        }
    }, [isStreaming, subagentMessage?.message?.parts]);

    const description = useMemo(() => getTaskDescription(part.input), [part.input]);
    const result = useMemo(() => getTaskResult(part.output), [part.output]);
    const hasSubagentOutput = subagentMessage?.message?.parts && subagentMessage.message.parts.length > 0;

    // Get text content from subagent message
    const subagentTextContent = useMemo(() => {
        if (!subagentMessage?.message?.parts) return null;
        const textParts = subagentMessage.message.parts.filter(
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            (p): p is { type: 'text'; text: string } => p.type === 'text' && typeof (p as any).text === 'string'
        );
        if (textParts.length === 0) return null;
        return textParts.map(p => p.text).join('\n');
    }, [subagentMessage?.message?.parts]);

    // Extract tool parts from subagent message
    const subagentToolParts = useMemo((): SubagentToolPart[] => {
        if (!subagentMessage?.message?.parts) return [];
        return subagentMessage.message.parts
            .filter(p => p.type.startsWith('tool-'))
            .map(p => {
                const part = p as { type: string; state?: string; toolCallId?: string; input?: Record<string, unknown> };
                let state = part.state || 'input-streaming';

                // When subagent is done streaming, treat incomplete tool states as completed
                // This handles cases where tool_output_set deltas weren't received
                if (!isStreaming && (state === 'input-streaming' || state === 'input-available')) {
                    state = 'output-available';
                }

                const toolName = extractToolName(part.type);
                const input = part.input;
                const summary = getToolInputSummary(toolName, input);

                return {
                    type: part.type,
                    toolName,
                    state,
                    toolCallId: part.toolCallId,
                    input,
                    summary,
                };
            });
    }, [subagentMessage?.message?.parts, isStreaming]);

    // Count tool calls in subagent
    const subagentToolCount = subagentToolParts.length;

    return (
        <div className="my-3 w-full max-w-xl rounded-md border">
            <Collapsible open={isOpen} onOpenChange={setIsOpen}>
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

                <CollapsibleContent className="border-t">
                    <div className="p-4 space-y-4">
                        {/* Subagent tool calls - always visible when streaming */}
                        {subagentToolParts.length > 0 && (
                            <div className="space-y-2">
                                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide flex items-center gap-2">
                                    <WrenchIcon className="size-3.5" />
                                    Tool Calls
                                    {isStreaming && <span className="text-primary animate-pulse font-normal normal-case">running...</span>}
                                </h4>
                                <div className="space-y-1">
                                    {subagentToolParts.map((toolPart, idx) => (
                                        <div
                                            key={toolPart.toolCallId || `tool-${idx}`}
                                            className="flex items-center gap-2 text-sm py-1.5 px-2.5 rounded-md bg-muted/30"
                                        >
                                            <div className="shrink-0">{getToolStateIcon(toolPart.state)}</div>
                                            <span className="font-mono text-xs font-medium shrink-0">{toolPart.toolName}</span>
                                            {toolPart.summary && (
                                                <span className="text-xs text-muted-foreground truncate min-w-0 flex-1" title={toolPart.summary}>
                                                    {toolPart.summary}
                                                </span>
                                            )}
                                            <span
                                                className={cn(
                                                    'text-xs shrink-0 ml-auto',
                                                    toolPart.state === 'output-available'
                                                        ? 'text-green-600'
                                                        : toolPart.state === 'output-error'
                                                          ? 'text-red-600'
                                                          : 'text-muted-foreground'
                                                )}
                                            >
                                                {toolPart.state === 'output-available'
                                                    ? '✓'
                                                    : toolPart.state === 'output-error'
                                                      ? '✗'
                                                      : toolPart.state === 'input-available'
                                                        ? '…'
                                                        : '○'}
                                            </span>
                                        </div>
                                    ))}
                                </div>
                            </div>
                        )}

                        {/* Subagent text output */}
                        {hasSubagentOutput && subagentTextContent && (
                            <div className="space-y-2">
                                <div
                                    className="flex items-center gap-2 text-xs text-muted-foreground cursor-pointer hover:text-foreground transition-colors"
                                    onClick={() => setShowSubagentDetails(!showSubagentDetails)}
                                >
                                    {showSubagentDetails ? <ChevronDownIcon className="size-3.5" /> : <ChevronRightIcon className="size-3.5" />}
                                    <span className="font-medium uppercase tracking-wide">Agent Output</span>
                                </div>

                                {showSubagentDetails && (
                                    <div className="rounded-md border border-border/60 bg-muted/20 p-3 max-h-[300px] overflow-auto">
                                        <Response className="text-sm">{subagentTextContent}</Response>
                                    </div>
                                )}

                                {!showSubagentDetails && (
                                    <div className="rounded-md border border-border/60 bg-muted/20 p-3 max-h-24 overflow-hidden relative">
                                        <div className="text-sm text-muted-foreground line-clamp-3">
                                            {subagentTextContent.slice(0, 200)}
                                            {subagentTextContent.length > 200 && '...'}
                                        </div>
                                        <div className="pointer-events-none absolute inset-x-0 bottom-0 h-6 bg-gradient-to-t from-muted/20 to-transparent" />
                                    </div>
                                )}
                            </div>
                        )}

                        {/* Final result */}
                        {result && part.state === 'output-available' && (
                            <div className="space-y-2">
                                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">Result</h4>
                                <div className="rounded-md border border-muted bg-muted/40 p-3 text-sm">
                                    <Response>{result}</Response>
                                </div>
                            </div>
                        )}

                        {/* Error output */}
                        {part.state === 'output-error' && part.errorText && (
                            <div className="space-y-2">
                                <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">Error</h4>
                                <div className="rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive">{part.errorText}</div>
                            </div>
                        )}
                    </div>
                </CollapsibleContent>
            </Collapsible>
        </div>
    );
});

export default TaskToolBlock;
