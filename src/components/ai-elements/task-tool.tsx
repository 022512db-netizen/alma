'use client';

import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { cn } from '@/lib/utils';
import type { ToolUIPart } from 'ai';
import { CheckCircleIcon, ChevronDownIcon, CircleIcon, ClockIcon, WrenchIcon, XCircleIcon, BotIcon, Loader2Icon, RotateCcwIcon } from 'lucide-react';
import type { SubagentMessage } from '@/types/streaming';
import { Response } from './response';
import { useReducedMotion } from 'framer-motion';
import { formatManagedAgentName } from '@/lib/managedAgents';
import { isTaskInterruptedByAppRestart } from './task-tool-utils';
import { useI18n } from '@/hooks';
import { toast } from 'sonner';

interface TaskToolBlockProps {
    part: ToolUIPart;
    subagentMessages?: SubagentMessage[];
    durationLabel?: string;
    descriptionOverride?: string;
    onResumeTask?: (taskId: string) => Promise<void> | void;
}

type ToolState = ToolUIPart['state'];

const getStatusBadge = (status: ToolState, isStreaming?: boolean) => {
    // Streaming subagent progress should take priority over the parent tool part state.
    if (isStreaming || status === 'input-streaming' || status === 'input-available') {
        return (
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground/70">
                <span className="size-1.5 rounded-full bg-amber-500/80 animate-pulse" />
                {isStreaming ? 'Streaming' : status === 'input-streaming' ? 'Pending' : 'Running'}
            </span>
        );
    }

    // Completed / responded states: minimal icon-only indicator (matches tool.tsx style)
    if (status === 'output-available' || status === 'approval-responded') {
        return (
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground/70">
                <CheckCircleIcon className="size-3.5 text-emerald-500/70 dark:text-emerald-400/60" />
                {status === 'output-available' ? 'Completed' : 'Responded'}
            </span>
        );
    }

    // Error / denied states: subtle colored text
    if (status === 'output-error' || status === 'output-denied') {
        return (
            <span className="inline-flex items-center gap-1 text-xs text-red-500/80 dark:text-red-400/70">
                <XCircleIcon className="size-3.5" />
                {status === 'output-error' ? 'Error' : 'Denied'}
            </span>
        );
    }

    // Approval requested
    if (status === 'approval-requested') {
        return (
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground/70">
                <ClockIcon className="size-3.5 animate-pulse" />
                Approval
            </span>
        );
    }

    return null;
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

const getTaskOutputTaskId = (input: unknown): string | null => {
    if (typeof input === 'object' && input !== null) {
        const inputObj = input as Record<string, unknown>;
        if (typeof inputObj.task_id === 'string' && inputObj.task_id.trim()) {
            return inputObj.task_id.trim();
        }
    }

    return null;
};

const getTaskTaskId = (output: unknown): string | null => {
    if (typeof output === 'object' && output !== null) {
        const outputObj = output as Record<string, unknown>;
        if (typeof outputObj.taskId === 'string' && outputObj.taskId.trim()) {
            return outputObj.taskId.trim();
        }
    }

    return null;
};

const getTaskAgentName = (input: unknown): string | null => {
    if (typeof input === 'object' && input !== null) {
        const inputObj = input as Record<string, unknown>;
        if (typeof inputObj.agent_id === 'string' && inputObj.agent_id.trim()) {
            return formatManagedAgentName(inputObj.agent_id);
        }
    }

    return null;
};

// Extract result from Task tool output
const getTaskResult = (output: unknown): string | null => {
    if (typeof output === 'object' && output !== null) {
        const outputObj = output as Record<string, unknown>;
        if (typeof outputObj.result === 'string' && outputObj.result) {
            return outputObj.result;
        }
        if (typeof outputObj.output === 'string' && outputObj.output) {
            return outputObj.output;
        }
        if (typeof outputObj.message === 'string') {
            return outputObj.message;
        }
    }
    return null;
};

const getTaskError = (output: unknown): string | null => {
    if (typeof output === 'object' && output !== null) {
        const outputObj = output as Record<string, unknown>;
        if (typeof outputObj.error === 'string' && outputObj.error) {
            return outputObj.error;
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
        case 'Terminal': // ACP coding agents (Claude Code) title the shell tool "Terminal"
            return truncateText((input.command ?? input.cmd) as string | undefined, 50);
        case 'Task':
            return input.description as string | undefined;
        default:
            // Try common field names — include `command`/`description` so ACP-titled
            // tools (Terminal, etc.) and others still show a meaningful preview.
            return (input.path || input.file_path || input.pattern || input.query || input.url || input.command || input.description) as string | undefined;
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
            return <CheckCircleIcon className="size-3.5 text-emerald-500/70 dark:text-emerald-400/60" />;
        case 'output-error':
        case 'output-denied':
            return <XCircleIcon className="size-3.5 text-red-500/80 dark:text-red-400/70" />;
        case 'input-streaming':
            return <Loader2Icon className="size-3.5 animate-spin text-muted-foreground" />;
        case 'input-available':
            return <Loader2Icon className="size-3.5 animate-spin text-primary" />;
        default:
            return <CircleIcon className="size-3.5 text-muted-foreground" />;
    }
};

// Format a tool input/output value for the expanded detail view.
const formatToolDetail = (value: unknown): string => {
    if (value == null) return '';
    if (typeof value === 'string') return value;
    try {
        return JSON.stringify(value, null, 2);
    } catch {
        return String(value);
    }
};

// Render a single tool part inline — click to expand and see the full input/output
// (e.g. the actual Terminal command and its result).
const ToolPartInline = memo(function ToolPartInline({
    part,
    isStreaming,
}: {
    part: { type: string; state?: string; toolCallId?: string; input?: Record<string, unknown>; output?: unknown };
    isStreaming: boolean;
}) {
    const [expanded, setExpanded] = useState(false);
    let state = part.state || 'input-streaming';

    // When subagent is done streaming, treat incomplete tool states as completed
    if (!isStreaming && (state === 'input-streaming' || state === 'input-available')) {
        state = 'output-available';
    }

    const toolName = extractToolName(part.type);
    const summary = getToolInputSummary(toolName, part.input);
    const hasInput = !!part.input && Object.keys(part.input).length > 0;
    const hasOutput = part.output != null && part.output !== '';
    const canExpand = hasInput || hasOutput;

    return (
        <div className="rounded-md bg-muted/30 overflow-hidden">
            <button
                type="button"
                onClick={() => canExpand && setExpanded(e => !e)}
                disabled={!canExpand}
                className={cn('flex w-full items-center gap-2 text-sm py-1.5 px-2.5 text-left', canExpand && 'cursor-pointer hover:bg-muted/50')}
            >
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
                        state === 'output-available'
                            ? 'text-emerald-500/70 dark:text-emerald-400/60'
                            : state === 'output-error'
                              ? 'text-red-500/80 dark:text-red-400/70'
                              : 'text-muted-foreground'
                    )}
                >
                    {state === 'output-available' ? '✓' : state === 'output-error' ? '✗' : state === 'input-available' ? '…' : '○'}
                </span>
                {canExpand && (
                    <ChevronDownIcon className={cn('size-3 shrink-0 text-muted-foreground/50 transition-transform duration-200', expanded && 'rotate-180')} />
                )}
            </button>
            {expanded && canExpand && (
                <div className="space-y-1.5 border-t border-border/40 px-2.5 pb-2 pt-1.5">
                    {hasInput && (
                        <div>
                            <div className="mb-0.5 text-[10px] uppercase tracking-wide text-muted-foreground/60">Input</div>
                            <pre className="max-h-60 overflow-auto whitespace-pre-wrap break-all rounded bg-background/50 px-2 py-1 font-mono text-[11px]">{formatToolDetail(part.input)}</pre>
                        </div>
                    )}
                    {hasOutput && (
                        <div>
                            <div className="mb-0.5 text-[10px] uppercase tracking-wide text-muted-foreground/60">Output</div>
                            <pre className="max-h-60 overflow-auto whitespace-pre-wrap break-all rounded bg-background/50 px-2 py-1 font-mono text-[11px]">{formatToolDetail(part.output)}</pre>
                        </div>
                    )}
                </div>
            )}
        </div>
    );
});

export const TaskToolBlock = memo(function TaskToolBlock({ part, subagentMessages, durationLabel, descriptionOverride, onResumeTask }: TaskToolBlockProps) {
    const latestSubagentMessage = subagentMessages?.[subagentMessages.length - 1];
    const isStreaming = subagentMessages?.some(message => message.isStreaming) ?? false;
    const hasSubagentContent = subagentMessages?.some(message => (message.message.parts?.length || 0) > 0) ?? false;
    const { t } = useI18n();
    const [isOpen, setIsOpen] = useState(false);
    const [isResuming, setIsResuming] = useState(false);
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
        if (isStreaming || hasSubagentContent) {
            setIsOpen(true);
        }
    }, [hasSubagentContent, isStreaming]);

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

    const description = useMemo(() => descriptionOverride || getTaskDescription(part.input), [descriptionOverride, part.input]);
    const agentName = useMemo(() => getTaskAgentName(part.input), [part.input]);
    const result = useMemo(() => getTaskResult(part.output), [part.output]);
    const taskError = useMemo(() => getTaskError(part.output), [part.output]);
    const taskId = useMemo(() => getTaskTaskId(part.output), [part.output]);
    const resumeTaskId = latestSubagentMessage?.taskId || taskId;
    const shouldHideResult = result === 'Agent started in background. Use TaskOutput to check results.';
    const canResumeAsNewRun = useMemo(
        () => Boolean(onResumeTask && resumeTaskId) && isTaskInterruptedByAppRestart(part.state, part.errorText, taskError),
        [onResumeTask, part.state, part.errorText, resumeTaskId, taskError]
    );

    // Count tool calls for badge
    const subagentToolCount = useMemo(() => {
        if (!subagentMessages || subagentMessages.length === 0) return 0;
        return subagentMessages.reduce((count, subagentMessage) => {
            return count + subagentMessage.message.parts.filter(p => p.type.startsWith('tool-')).length;
        }, 0);
    }, [subagentMessages]);

    const handleResumeAsNewRun = useCallback(async () => {
        if (!onResumeTask || !resumeTaskId || isResuming) return;

        setIsResuming(true);
        try {
            await onResumeTask(resumeTaskId);
        } catch (error) {
            console.error('[TaskToolBlock] Failed to resume interrupted task as new run:', error);
            toast.error(t('chat.taskResume.resumeFailed'));
        } finally {
            setIsResuming(false);
        }
    }, [isResuming, onResumeTask, resumeTaskId, t]);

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

    const renderParts = (subagentMessage: SubagentMessage) => {
        if (!subagentMessage.message.parts || subagentMessage.message.parts.length === 0) {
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
                const toolPart = p as { type: string; state?: string; toolCallId?: string; input?: Record<string, unknown>; output?: unknown };
                return <ToolPartInline key={toolPart.toolCallId || `tool-${idx}`} part={toolPart} isStreaming={subagentMessage.isStreaming} />;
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
                            {agentName && (
                                <Badge variant="outline" className="rounded-full text-[10px] uppercase tracking-[0.18em]">
                                    {agentName}
                                </Badge>
                            )}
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
                                {subagentMessages?.map((subagentMessage, index) => (
                                    <div
                                        key={subagentMessage.taskId}
                                        className={cn('space-y-2', subagentMessages.length > 1 && 'rounded-md border border-border/60 bg-muted/20 p-3')}
                                    >
                                        {subagentMessages.length > 1 && (
                                            <div className="flex items-center gap-2">
                                                <Badge variant="secondary" className="text-[10px] uppercase tracking-[0.18em]">
                                                    {t('chat.taskResume.runLabel', { index: index + 1 })}
                                                </Badge>
                                                {subagentMessage.isStreaming && (
                                                    <span className="text-xs text-muted-foreground">{t('chat.taskResume.resuming')}</span>
                                                )}
                                            </div>
                                        )}
                                        {renderParts(subagentMessage)}
                                    </div>
                                ))}

                                {/* Final result */}
                                {result && part.state === 'output-available' && !taskError && !shouldHideResult && (
                                    <div className="space-y-2 pt-2 border-t mt-3">
                                        <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">Result</h4>
                                        <div className="rounded-md border border-muted bg-muted/40 p-3 text-sm">
                                            <Response>{result}</Response>
                                        </div>
                                    </div>
                                )}

                                {taskError && part.state === 'output-available' && (
                                    <div className="space-y-2 pt-2 border-t mt-3">
                                        <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">Error</h4>
                                        <div className="rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive">
                                            {taskError}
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
                                        {canResumeAsNewRun && (
                                            <div className="flex flex-col items-start gap-2">
                                                <Button
                                                    type="button"
                                                    variant="outline"
                                                    size="sm"
                                                    onClick={() => void handleResumeAsNewRun()}
                                                    disabled={isResuming}
                                                >
                                                    {isResuming ? (
                                                        <Loader2Icon className="mr-2 size-4 animate-spin" />
                                                    ) : (
                                                        <RotateCcwIcon className="mr-2 size-4" />
                                                    )}
                                                    {isResuming ? t('chat.taskResume.resuming') : t('chat.taskResume.resumeAsNewRun')}
                                                </Button>
                                                <p className="text-xs text-muted-foreground">{t('chat.taskResume.resumeHint')}</p>
                                            </div>
                                        )}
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

export const TaskOutputToolBlock = memo(function TaskOutputToolBlock({
    part,
    subagentMessages,
    durationLabel,
}: Omit<TaskToolBlockProps, 'descriptionOverride'>) {
    const taskId = useMemo(() => getTaskOutputTaskId(part.input), [part.input]);
    const description = taskId ? `TaskOutput ${taskId.slice(0, 8)}` : 'TaskOutput';

    return <TaskToolBlock part={part} subagentMessages={subagentMessages} durationLabel={durationLabel} descriptionOverride={description} />;
});

export default TaskToolBlock;
