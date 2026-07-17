'use client';

import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { cn } from '@/lib/utils';
import type { ToolUIPart } from 'ai';
import { CheckCircleIcon, ChevronDownIcon, ClockIcon, WrenchIcon, XCircleIcon, BotIcon, Loader2Icon, RotateCcwIcon } from 'lucide-react';
import type { SubagentMessage } from '@/types/streaming';
import { Response } from './response';
import { ToolInput, ToolOutput, BashToolContent, ToolOpenContext } from './tool';
import { WorkingDotGrid } from './working-dot-grid';

// ACP coding agents (Claude Code) title their tools differently from Alma's internal
// tool names ("Terminal" vs "Bash", "Read File" vs "Read"). Map them so the shared
// Tool renderer applies the same custom display (terminal output, edit diffs, etc.).
const ACP_TO_INTERNAL_TOOL_NAME: Record<string, string> = {
    Terminal: 'Bash',
    'Read File': 'Read',
    'Write File': 'Write',
    'Edit File': 'Edit',
};
const normalizeSubagentToolName = (name: string): string => ACP_TO_INTERNAL_TOOL_NAME[name] ?? name;

// Cheap one-line preview for the COLLAPSED row (no syntax highlighting / heavy work).
const truncateSummary = (s: string | undefined, max = 60): string | undefined => (s && s.length > max ? s.slice(0, max) + '…' : s);
const getCollapsedSummary = (toolName: string, input?: Record<string, unknown>): string | undefined => {
    if (!input) return undefined;
    const str = (k: string): string | undefined => (typeof input[k] === 'string' ? (input[k] as string) : undefined);
    if (toolName === 'Bash') return truncateSummary(str('command') ?? str('cmd'));
    const fp = str('file_path');
    if (fp) return fp.split('/').pop() || fp;
    return truncateSummary(str('path') || str('pattern') || str('query') || str('url') || str('command') || str('description'));
};
import { useReducedMotion } from 'framer-motion';
import useSWR from 'swr';
import { chatApiClient } from '@/services';
import { formatManagedAgentName } from '@/lib/managedAgents';
import { isTaskInterruptedByAppRestart } from './task-tool-utils';
import { useI18n } from '@/hooks';
import { toast } from 'sonner';

interface TaskToolBlockProps {
    part: ToolUIPart;
    subagentMessages?: SubagentMessage[];
    durationLabel?: string;
    descriptionOverride?: string;
    /** Whether the parent assistant message is still streaming (ACP async agents finish only when the turn settles). */
    messageStreaming?: boolean;
    onResumeTask?: (taskId: string) => Promise<void> | void;
}

type ToolState = ToolUIPart['state'];

const getStatusBadge = (status: ToolState, isStreaming?: boolean, asyncRunning?: boolean) => {
    // Streaming subagent progress should take priority over the parent tool part state.
    // A 3×3 dot grid pulsing in a diagonal wave signals live activity (Codex-style).
    if (isStreaming || asyncRunning || status === 'input-streaming' || status === 'input-available') {
        return (
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground/70">
                <WorkingDotGrid />
                <span className="whitespace-nowrap">
                    {asyncRunning && !isStreaming ? 'Running' : isStreaming ? 'Streaming' : status === 'input-streaming' ? 'Pending' : 'Running'}
                </span>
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

// Extract plain text from a single ACP content block. ACP (Claude Code) tool
// results are arrays of these; tolerate both the rawOutput shape ({type:'text',text})
// and the content shape ({type:'content',content:{type:'text',text}}).
const acpBlockText = (block: unknown): string | null => {
    if (typeof block === 'string') return block;
    if (block !== null && typeof block === 'object') {
        const b = block as Record<string, unknown>;
        if (b.type === 'text' && typeof b.text === 'string') return b.text;
        if (b.type === 'content' && b.content !== null && typeof b.content === 'object') {
            const inner = b.content as Record<string, unknown>;
            if (inner.type === 'text' && typeof inner.text === 'string') return inner.text;
        }
        if (typeof b.text === 'string') return b.text;
    }
    return null;
};

// claude-code-acp appends a subagent resume/usage trailer block
// ("agentId: … <usage>…</usage>") to Task results — pure metadata, not worth showing.
// The async-launch boilerplate ("Async agent launched successfully. agentId: …
// (internal ID - do not mention to user…)") is likewise harness-internal noise:
// the nested tool calls and the running/completed badge tell the real story.
const isSubagentMetaText = (t: string): boolean => {
    const s = t.trim();
    return /^agentId:\s/.test(s) || s.startsWith('Async agent launched successfully');
};

const joinAcpBlocks = (blocks: unknown[]): string | null => {
    const text = blocks
        .map(acpBlockText)
        .filter((t): t is string => !!t && !isSubagentMetaText(t))
        .join('\n\n')
        .trim();
    return text || null;
};

// Extract displayable result text from a Task tool output. Handles:
//  - Alma-native shapes: { result | output | message: string }
//  - ACP (Claude Code) shape: an array of content blocks, or { content: [...] }
//  - a plain string
const getTaskResult = (output: unknown): string | null => {
    if (typeof output === 'string') {
        return output.trim() ? output : null;
    }
    if (Array.isArray(output)) {
        return joinAcpBlocks(output);
    }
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
        // ACP content-block wrapper: { content: [...] }
        if (Array.isArray(outputObj.content)) {
            return joinAcpBlocks(outputObj.content);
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

// Status metadata from a TaskOutput tool result ({ status, task_id, updatedAt, ... }).
// Lets the empty-output fallback say WHAT happened ("completed, no text output" /
// "task not found") instead of a bare "No output". Task tool results without a status
// field return null and keep the generic fallback.
const getTaskStatusInfo = (output: unknown): { status: string; taskId: string | null; updatedAt: string | null } | null => {
    if (typeof output !== 'object' || output === null) return null;
    const outputObj = output as Record<string, unknown>;
    if (typeof outputObj.status !== 'string' || !outputObj.status) return null;
    return {
        status: outputObj.status,
        taskId: typeof outputObj.task_id === 'string' && outputObj.task_id ? outputObj.task_id : null,
        updatedAt: typeof outputObj.updatedAt === 'string' ? outputObj.updatedAt : null,
    };
};

// Snapshot statuses that mean "the task hadn't finished when this tool call ran" —
// the one case where the persisted output goes stale and is worth live-refreshing.
const NON_TERMINAL_TASK_STATUSES = new Set(['created', 'resumed', 'running']);

// taskOutput.ts returns this placeholder when read while the task is still running;
// once we track the live status it's redundant (and eventually wrong).
const STALE_RUNNING_PLACEHOLDER = 'Task is still running...';

type LiveTaskStatus = {
    status: string;
    updatedAt?: string | null;
    result?: { success?: boolean; result?: string; error?: string } | null;
};

const formatTaskTimestamp = (iso: string): string | null => {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return null;
    return d.toLocaleTimeString();
};

// Extract tool name from part type (e.g., "tool-Read" -> "Read")
const extractToolName = (partType: string): string => {
    if (partType.startsWith('tool-')) {
        return partType.replace(/^tool-/, '');
    }
    return partType;
};

// Render a single subagent tool part. The COLLAPSED row is intentionally lightweight
// (a harness run can produce hundreds of these; mounting the full Tool stack —
// Collapsible + ToolContent's height-measuring useLayoutEffect — for all of them made
// scrolling janky). The heavy main-agent content (ToolInput/ToolOutput/BashToolContent)
// is lazily mounted ONLY when the row is expanded, so the expanded view stays
// pixel-consistent with the main agent while collapsed rows cost almost nothing.
const ToolPartInline = memo(function ToolPartInline({
    part,
    isStreaming,
}: {
    part: { type: string; state?: string; toolCallId?: string; input?: Record<string, unknown>; output?: unknown };
    isStreaming: boolean;
}) {
    const [expanded, setExpanded] = useState(false);
    let state = (part.state || 'input-streaming') as ToolUIPart['state'];

    // When subagent is done streaming, treat incomplete tool states as completed
    if (!isStreaming && (state === 'input-streaming' || state === 'input-available')) {
        state = 'output-available';
    }

    const toolName = normalizeSubagentToolName(extractToolName(part.type));
    const isBashTool = toolName === 'Bash';
    const isRunning = state === 'input-available' || state === 'input-streaming';
    const summary = getCollapsedSummary(toolName, part.input);
    const hasDetail = (!!part.input && Object.keys(part.input).length > 0) || (part.output != null && part.output !== '');

    return (
        <div className="overflow-hidden rounded-lg">
            <button
                type="button"
                onClick={() => hasDetail && setExpanded(e => !e)}
                disabled={!hasDetail}
                className={cn(
                    'flex w-full items-center gap-2 px-2.5 py-2 text-left transition-colors duration-150',
                    hasDetail && 'cursor-pointer hover:bg-muted/50'
                )}
            >
                <span
                    className={cn(
                        'shrink-0 text-xs',
                        state === 'output-available'
                            ? 'text-emerald-500/70 dark:text-emerald-400/60'
                            : state === 'output-error' || state === 'output-denied'
                              ? 'text-red-500/80 dark:text-red-400/70'
                              : 'text-muted-foreground'
                    )}
                >
                    {isRunning ? '◌' : state === 'output-available' ? '✓' : state === 'output-error' || state === 'output-denied' ? '✗' : '○'}
                </span>
                <span className="shrink-0 font-mono text-xs font-medium">{toolName}</span>
                {summary && (
                    <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground" title={summary}>
                        {summary}
                    </span>
                )}
                {hasDetail && (
                    <ChevronDownIcon
                        className={cn('ml-auto size-3.5 shrink-0 text-muted-foreground/40 transition-transform duration-200', expanded && 'rotate-180')}
                    />
                )}
            </button>
            {expanded && hasDetail && (
                // Provide an OPEN ToolOpenContext so the main-agent renderers reveal their
                // content; only mounted while expanded, so the cost is paid per open row.
                <ToolOpenContext.Provider value={true}>
                    <div className="border-t border-border/40">
                        {isBashTool ? (
                            <BashToolContent input={part.input} output={part.output} isStreaming={isRunning} />
                        ) : (
                            <>
                                <ToolInput input={part.input} output={part.output} toolName={toolName} />
                                <ToolOutput
                                    output={part.output}
                                    toolName={toolName}
                                    defaultCollapsed={toolName === 'Edit' || toolName === 'Write'}
                                    isStreaming={isRunning}
                                />
                            </>
                        )}
                    </div>
                </ToolOpenContext.Provider>
            )}
        </div>
    );
});

export const TaskToolBlock = memo(function TaskToolBlock({
    part,
    subagentMessages,
    durationLabel,
    descriptionOverride,
    messageStreaming,
    onResumeTask,
}: TaskToolBlockProps) {
    const latestSubagentMessage = subagentMessages?.[subagentMessages.length - 1];
    const isStreaming = subagentMessages?.some(message => message.isStreaming) ?? false;
    // ACP async agent: the Task tool "completed" immediately (launch acknowledged) but
    // the agent keeps working in the background. The agent settles the turn only after
    // background tasks drain, so "message still streaming" ⇒ the agent is still running.
    const asyncRunning = (part as { asyncAgentLaunched?: boolean }).asyncAgentLaunched === true && messageStreaming === true;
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
    // Internal scroll area of the expanded card (viewport-capped). While the subagent
    // streams we keep it pinned to the bottom unless the user scrolled up to read.
    const scrollAreaRef = useRef<HTMLDivElement>(null);
    const stickToBottomRef = useRef(true);

    const handleScrollAreaScroll = useCallback(() => {
        const el = scrollAreaRef.current;
        if (!el) return;
        stickToBottomRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 48;
    }, []);

    // Follow the newest activity while the subagent works (native streaming or an
    // ACP async agent). Re-runs on every content update; cheap (a scrollTop write).
    useEffect(() => {
        if (!isOpen || !(isStreaming || asyncRunning)) return;
        const el = scrollAreaRef.current;
        if (el && stickToBottomRef.current) {
            el.scrollTop = el.scrollHeight;
        }
    }, [isOpen, isStreaming, asyncRunning, subagentMessages]);

    // Auto-expand when streaming starts or when there are parts,
    // but only if the user hasn't explicitly collapsed the card
    useEffect(() => {
        if (userCollapsedRef.current) return;
        if (isStreaming || asyncRunning || hasSubagentContent) {
            setIsOpen(true);
        }
    }, [hasSubagentContent, isStreaming, asyncRunning]);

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

    // Live task status. The persisted tool output is a snapshot from when the call ran;
    // if that snapshot says the task was still in flight, poll the task registry until
    // it reaches a terminal state so the card resolves in real time instead of showing
    // "still running" forever. Terminal snapshots (the overwhelming majority) never poll.
    const snapshotStatusInfo = useMemo(() => getTaskStatusInfo(part.output), [part.output]);
    const snapshotNonTerminal = !!snapshotStatusInfo && NON_TERMINAL_TASK_STATUSES.has(snapshotStatusInfo.status);
    const [livePollStopped, setLivePollStopped] = useState(false);
    const livePollTaskId = snapshotNonTerminal && !livePollStopped ? snapshotStatusInfo.taskId : null;
    const { data: liveTask } = useSWR<LiveTaskStatus | null>(
        livePollTaskId ? ['agent-task-live-status', livePollTaskId] : null,
        async (): Promise<LiveTaskStatus | null> => {
            try {
                const detail = await chatApiClient.getAgentTaskDetail(livePollTaskId!);
                return detail.task;
            } catch (err) {
                // The registry drops tasks on restart/cleanup — resolve as gone, stop polling.
                if (err instanceof Error && /not found/i.test(err.message)) return { status: 'not_found' };
                throw err;
            }
        },
        {
            revalidateOnFocus: false,
            refreshInterval: latest => (latest && !NON_TERMINAL_TASK_STATUSES.has(latest.status) ? 0 : 2500),
            onError: () => setLivePollStopped(true),
        }
    );
    const liveTerminal = !!liveTask && !NON_TERMINAL_TASK_STATUSES.has(liveTask.status);
    // "Running" is only claimed while we can actually verify it (an active poll that
    // hasn't reached a terminal state); otherwise fall back to the static tool state.
    const liveRunning = !!livePollTaskId && !liveTerminal;

    // Once we know the snapshot predates task completion, the snapshot's output/error are
    // stale: prefer the live final result/error, and drop the "still running" placeholder.
    const displayResult = useMemo(() => {
        if (!snapshotNonTerminal) return result;
        if (liveTerminal) return (typeof liveTask?.result?.result === 'string' && liveTask.result.result) || null;
        return result === STALE_RUNNING_PLACEHOLDER ? null : result;
    }, [snapshotNonTerminal, liveTerminal, liveTask, result]);
    const displayError = useMemo(() => {
        if (!snapshotNonTerminal) return taskError;
        if (liveTerminal) return (typeof liveTask?.result?.error === 'string' && liveTask.result.error) || null;
        return null;
    }, [snapshotNonTerminal, liveTerminal, liveTask, taskError]);

    // Empty-output fallback label: prefer the task's (live, else snapshot) status
    // metadata over a bare "No output".
    const emptyOutputLabel = useMemo(() => {
        const info = snapshotNonTerminal && liveTask ? { status: liveTask.status, updatedAt: liveTask.updatedAt ?? null } : snapshotStatusInfo;
        const key =
            info?.status === 'completed'
                ? 'statusCompletedNoOutput'
                : info?.status === 'failed'
                  ? 'statusFailedNoDetail'
                  : info?.status === 'not_found'
                    ? 'statusNotFound'
                    : info?.status
                      ? 'statusStillRunning'
                      : 'noOutput';
        const label = t(`chat.taskResume.${key}`);
        const time = info?.updatedAt ? formatTaskTimestamp(info.updatedAt) : null;
        return time ? `${label} · ${time}` : label;
    }, [snapshotNonTerminal, liveTask, snapshotStatusInfo, t]);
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

        // While the subagent is streaming, its content grows on every delta. Animating each of
        // those height changes (260ms transition) makes virtua's scrollSize change every frame,
        // which fights the message list's auto-scroll follow loop and shows up as constant UI
        // "jumping". Let the card grow instantly while streaming; only animate height on
        // user-driven expand/collapse once streaming has settled.
        if (!isOpen || prefersReducedMotion || isStreaming || asyncRunning) {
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
    }, [clearHeightAnimation, isOpen, prefersReducedMotion, isStreaming, asyncRunning]);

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
                            {getStatusBadge(part.state, isStreaming, asyncRunning || liveRunning)}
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
                            {/* Viewport-capped internal scroll: long subagent transcripts scroll
                                within the card instead of growing it unbounded (which made the
                                content effectively unscrollable inside the virtualized list).
                                No overscroll-behavior override: when the inner scroller hits its
                                top/bottom, the wheel gesture should chain to the thread scroll. */}
                            <div ref={scrollAreaRef} onScroll={handleScrollAreaScroll} className="p-4 space-y-2 max-h-[min(60vh,640px)] overflow-y-auto">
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
                                {displayResult && part.state === 'output-available' && !displayError && !shouldHideResult && (
                                    <div className="space-y-2 pt-2 border-t mt-3">
                                        <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">Result</h4>
                                        <div className="rounded-md border border-muted bg-muted/40 p-3 text-sm">
                                            <Response>{displayResult}</Response>
                                        </div>
                                    </div>
                                )}

                                {displayError && part.state === 'output-available' && (
                                    <div className="space-y-2 pt-2 border-t mt-3">
                                        <h4 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">Error</h4>
                                        <div className="rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive">
                                            {displayError}
                                        </div>
                                    </div>
                                )}

                                {/* No textual output to show — surface the task's status metadata
                                    (completed / failed / not found / still running, plus finish time) so
                                    the card isn't rendered as an unexplained empty "Completed" shell.
                                    While the task is genuinely still running this line live-updates via
                                    the poll above and resolves to its final state. */}
                                {part.state === 'output-available' &&
                                    !displayResult &&
                                    !displayError &&
                                    !shouldHideResult &&
                                    !hasSubagentContent &&
                                    !isStreaming &&
                                    !asyncRunning && <div className="pt-2 border-t mt-3 text-sm text-muted-foreground/70 italic">{emptyOutputLabel}</div>}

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
