'use client';

import { memo, useMemo, useState } from 'react';
import { Badge } from '@/components/ui/badge';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { cn } from '@/lib/utils';
import type { ToolUIPart } from 'ai';
import { CheckCircleIcon, ChevronDownIcon, ChevronRightIcon, CircleIcon, ClockIcon, PlayIcon, WrenchIcon, XCircleIcon, BotIcon } from 'lucide-react';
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

export const TaskToolBlock = memo(function TaskToolBlock({ part, subagentMessage, durationLabel }: TaskToolBlockProps) {
    const [isOpen, setIsOpen] = useState(false);
    const [showSubagentDetails, setShowSubagentDetails] = useState(false);

    const description = useMemo(() => getTaskDescription(part.input), [part.input]);
    const result = useMemo(() => getTaskResult(part.output), [part.output]);
    const isStreaming = subagentMessage?.isStreaming ?? false;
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

    // Count tool calls in subagent
    const subagentToolCount = useMemo(() => {
        if (!subagentMessage?.message?.parts) return 0;
        return subagentMessage.message.parts.filter(p => p.type.startsWith('tool-')).length;
    }, [subagentMessage?.message?.parts]);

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
                        {/* Subagent streaming output */}
                        {hasSubagentOutput && (
                            <div className="space-y-2">
                                <div
                                    className="flex items-center gap-2 text-xs text-muted-foreground cursor-pointer hover:text-foreground transition-colors"
                                    onClick={() => setShowSubagentDetails(!showSubagentDetails)}
                                >
                                    {showSubagentDetails ? <ChevronDownIcon className="size-3.5" /> : <ChevronRightIcon className="size-3.5" />}
                                    <span className="font-medium uppercase tracking-wide">Agent Output</span>
                                    {isStreaming && <span className="text-primary animate-pulse">streaming...</span>}
                                </div>

                                {showSubagentDetails && subagentTextContent && (
                                    <div className="rounded-md border border-border/60 bg-muted/20 p-3 max-h-[300px] overflow-auto">
                                        <Response className="text-sm">{subagentTextContent}</Response>
                                    </div>
                                )}

                                {!showSubagentDetails && subagentTextContent && (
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
