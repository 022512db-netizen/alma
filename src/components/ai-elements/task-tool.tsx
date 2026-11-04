'use client';

import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { cn } from '@/lib/utils';
// getStatusBadge/getTaskDescription run outside components — they use the
// i18n instance directly; TaskToolBlock subscribes via useI18n for re-render.
import i18n from '@/lib/i18n';
import type { ToolUIPart } from 'ai';
import { CheckCircleIcon, ChevronDownIcon, ClockIcon, XCircleIcon, BotIcon, Loader2Icon, RotateCcwIcon } from 'lucide-react';
import type { SubagentMessage } from '@/types/streaming';
import { Response } from './response';
import { Tool, ToolContent, ToolInput, ToolOutput, BashToolContent, CARD_CODE_BLOCK_CLASS, RESULT_MARKDOWN_CLASS } from './tool';
import { ActivitySegment, type ActivityItem } from './activity-segment';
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
import { useReducedMotion } from 'framer-motion';
import useSWR from 'swr';
import { chatApiClient } from '@/services';
import { formatManagedAgentName } from '@/lib/managedAgents';
import { isTaskInterruptedByAppRestart } from './task-tool-utils';
import { useI18n } from '@/hooks';
import { useLiveHeightFloor } from '@/hooks/useLiveHeightFloor';
import { subagentRunKey } from '@/lib/subagentMessageUtils';
import { stripModelMarkers } from '@/lib/toolOutputMarkers';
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
                    {asyncRunning && !isStreaming
                        ? i18n.t('taskTool.running')
                        : isStreaming
                          ? i18n.t('taskTool.streaming')
                          : status === 'input-streaming'
                            ? i18n.t('taskTool.pending')
                            : i18n.t('taskTool.running')}
                </span>
            </span>
        );
    }

    // Completed / responded states: minimal icon-only indicator (matches tool.tsx style)
    if (status === 'output-available' || status === 'approval-responded') {
        return (
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground/70">
                <CheckCircleIcon className="size-3.5 text-emerald-500/70 dark:text-emerald-400/60" />
                {status === 'output-available' ? i18n.t('taskTool.completed') : i18n.t('taskTool.approvalResponded')}
            </span>
        );
    }

    // Error / denied states: subtle colored text
    if (status === 'output-error' || status === 'output-denied') {
        return (
            <span className="inline-flex items-center gap-1 text-xs text-red-500/80 dark:text-red-400/70">
                <XCircleIcon className="size-3.5" />
                {status === 'output-error' ? i18n.t('taskTool.error') : i18n.t('taskTool.denied')}
            </span>
        );
    }

    // Approval requested
    if (status === 'approval-requested') {
        return (
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground/70">
                <ClockIcon className="size-3.5 animate-pulse" />
                {i18n.t('taskTool.approvalRequested')}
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
    return i18n.t('activity.taskFallback');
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

type SubagentToolPart = {
    type: string;
    state?: string;
    toolCallId?: string;
    input?: Record<string, unknown>;
    output?: unknown;
    errorText?: string;
    /** Rolling tail of live Bash stdout/stderr while the tool runs (subagentAccumulator). */
    streamingOutput?: { stdout: string; stderr: string };
};

// Normalize a subagent tool part for the shared ActivitySegment: map ACP tool
// titles to internal names (so phase icons and terse rows match the main agent)
// and, once the subagent is done streaming, coerce incomplete tool states to
// completed.
const normalizeSubagentToolPart = (p: SubagentToolPart, isStreaming: boolean): SubagentToolPart => {
    const toolName = normalizeSubagentToolName(extractToolName(p.type));
    let state = p.state || 'input-streaming';
    if (!isStreaming && (state === 'input-streaming' || state === 'input-available')) {
        state = 'output-available';
    }
    if (`tool-${toolName}` === p.type && state === p.state) return p;
    return { ...p, type: `tool-${toolName}`, state };
};

// Detail body for one subagent tool row, mounted by ActivitySegment when the
// row is expanded — the SAME headless content the main agent's ToolCallBlock
// renders in segment context (bare bash block / bare diff / input+output).
// Collapsed rows never mount this, so hundreds of them stay cheap.
const SubagentToolDetail = memo(function SubagentToolDetail({ part }: { part: SubagentToolPart }) {
    const toolName = extractToolName(part.type);
    const isBashTool = toolName === 'Bash';
    const isRunning = part.state === 'input-available' || part.state === 'input-streaming';

    return (
        // The terse row IS the header, content arrives open. Tool provides the open
        // Collapsible + ToolOpenContext the inner renderers expect.
        <Tool defaultOpen>
            {isBashTool ? (
                <BashToolContent
                    input={part.input}
                    output={part.output}
                    errorText={part.errorText}
                    streamingOutput={isRunning ? part.streamingOutput : undefined}
                    isStreaming={isRunning}
                    bare
                />
            ) : (
                <ToolContent>
                    <ToolInput input={part.input} output={part.output} toolName={toolName} bareDiff />
                    {/* Headless Edit/Write shows ONLY the diff — the raw result JSON
                        is noise there. Errors still surface. */}
                    {!((toolName === 'Edit' || toolName === 'Write') && !part.errorText) && (
                        <ToolOutput output={part.output} errorText={part.errorText} toolName={toolName} isStreaming={isRunning} />
                    )}
                </ToolContent>
            )}
        </Tool>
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
    // Start in the state the auto-expand effect below would settle on. Mounting
    // closed and opening one commit later grew the card by its whole subagent
    // transcript (500–2,300 px) right after the virtual list mounted it — the
    // list then corrected the scroll position by that much, which is exactly the
    // "content I was reading got pushed out" flicker while scrolling.
    const [isOpen, setIsOpen] = useState(() => isStreaming || asyncRunning || hasSubagentContent);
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
    const scrollContentRef = useRef<HTMLDivElement>(null);
    // The subagent's own activity rail shrinks on every phase swap; hold the
    // scroll area at its high-water mark while the agent works so the card (and
    // the thread pinned under it) only ever grows. Released instantly when the
    // run ends: the wrapper's own height animation below owns any easing here,
    // and the parent message's floor still holds the thread steady at that point.
    useLiveHeightFloor(scrollAreaRef, scrollContentRef, isOpen && (isStreaming || asyncRunning), { release: 'instant' });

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

    const description = useMemo(() => descriptionOverride || getTaskDescription(part.input), [descriptionOverride, part.input]);
    const agentName = useMemo(() => getTaskAgentName(part.input), [part.input]);
    const result = useMemo(() => {
        const r = getTaskResult(part.output);
        // The `[alma compacted …]` markers are for the model, not the reader.
        return r === null ? null : stripModelMarkers(r);
    }, [part.output]);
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

    const runHeightTransition = useCallback(
        (fromHeight: number, toHeight: number, onDone?: () => void) => {
            const heightWrapper = heightWrapperRef.current;
            if (!heightWrapper) {
                onDone?.();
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
                heightWrapper.style.height = `${toHeight}px`;
                animationFrameRef.current = null;
            });

            cleanupTimerRef.current = window.setTimeout(() => {
                cleanupTimerRef.current = null;
                if (onDone) onDone();
                else clearHeightAnimation();
            }, 300);
        },
        [clearHeightAnimation]
    );

    // User toggles glide (height 0 ⇄ content); programmatic open/close (auto
    // expand on stream start, auto collapse on finish) stays instant so it
    // never fights the list's scroll follow. `closing` keeps the content
    // mounted through the collapse while the chevron already points closed.
    const [closing, setClosing] = useState(false);
    const openAnimationPendingRef = useRef(false);
    const cardRef = useRef<HTMLDivElement>(null);
    const handleOpenChange = useCallback(
        (open: boolean) => {
            if (open) {
                openAnimationPendingRef.current = !prefersReducedMotion;
                setClosing(false);
                setIsOpen(true);
                return;
            }
            userCollapsedRef.current = true;
            // Collapsing from INSIDE a long card (header pinned to the top of the
            // chat): the card's top sits far above the scroll position, so the
            // virtualized list "compensates" for the shrink by scrolling up by
            // the whole transcript height and the reader lands on older turns
            // (user report: 收起子agent 会跳转到顶部). First bring the card's own
            // top to where the pinned header is drawn — nothing moves on screen,
            // the header is already there — then close instantly: the shrink now
            // happens below the scroll position, so there is nothing to
            // compensate, the header stays under the pointer and the next turn
            // comes up right beneath it. The close waits a frame after the
            // scroll: react-virtuoso reads scrollTop from its scroll listener, and
            // a shrink it sees before that still measures against the old
            // position and gets "compensated" with a scrollBy of the full height.
            const card = cardRef.current;
            const header = card?.querySelector('[data-task-card-header]');
            if (card && header) {
                const headerTop = header.getBoundingClientRect().top;
                const offset = headerTop - card.getBoundingClientRect().top;
                if (offset > 1) {
                    let scroller = card.parentElement;
                    while (scroller) {
                        const { overflowY } = getComputedStyle(scroller);
                        if (overflowY === 'auto' || overflowY === 'scroll') break;
                        scroller = scroller.parentElement;
                    }
                    if (scroller) {
                        // Reading gesture: keep follow-to-bottom from re-pinning.
                        window.dispatchEvent(new CustomEvent('alma-activity-toggle'));
                        scroller.scrollTop -= offset;
                        clearHeightAnimation();
                        requestAnimationFrame(() =>
                            requestAnimationFrame(() => {
                                setClosing(false);
                                setIsOpen(false);
                            })
                        );
                        return;
                    }
                }
            }
            const heightWrapper = heightWrapperRef.current;
            if (prefersReducedMotion || !heightWrapper) {
                setIsOpen(false);
                return;
            }
            setClosing(true);
            runHeightTransition(Math.round(heightWrapper.getBoundingClientRect().height), 0, () => {
                // Styles are cleared by the height effect once the content has
                // unmounted — clearing them here first would flash the full card.
                setIsOpen(false);
                setClosing(false);
            });
        },
        [clearHeightAnimation, prefersReducedMotion, runHeightTransition]
    );

    useLayoutEffect(() => {
        const heightWrapper = heightWrapperRef.current;
        const measuredContent = measuredContentRef.current;
        if (!heightWrapper || !measuredContent) return;

        // While the subagent is streaming, its content grows on every delta. Animating each of
        // those height changes (260ms transition) makes virtua's scrollSize change every frame,
        // which fights the message list's auto-scroll follow loop and shows up as constant UI
        // "jumping". Let the card grow instantly while streaming; only animate height on
        // user-driven expand/collapse once streaming has settled.
        if (!isOpen || prefersReducedMotion || isStreaming || asyncRunning) {
            clearHeightAnimation();
            return;
        }

        // The animation baseline comes from the observer's initial delivery
        // (ResizeObserver reports the current size right after observe()), not
        // from a getBoundingClientRect() here: this runs inside React's commit
        // for every Task card the virtual list mounts, where a synchronous read
        // forced a full layout of the whole list (~20 ms each on a long thread).
        let seeded = false;
        const observer = new ResizeObserver(entries => {
            const entry = entries[0];
            if (!entry) return;

            const nextHeight = Math.round(entry.contentRect.height);
            if (!seeded) {
                seeded = true;
                lastContentHeightRef.current = nextHeight;
                return;
            }
            const previousHeight = lastContentHeightRef.current ?? nextHeight;
            lastContentHeightRef.current = nextHeight;

            if (Math.abs(nextHeight - previousHeight) < 2) {
                return;
            }

            const fromHeight = heightWrapper.style.height ? Math.round(heightWrapper.getBoundingClientRect().height) : previousHeight;
            if (Math.abs(nextHeight - fromHeight) < 2) {
                return;
            }

            runHeightTransition(fromHeight, nextHeight);
        });

        observer.observe(measuredContent);

        return () => {
            observer.disconnect();
            clearHeightAnimation();
        };
    }, [clearHeightAnimation, runHeightTransition, isOpen, prefersReducedMotion, isStreaming, asyncRunning]);

    // Expand: the content has just mounted at full height; glide the wrapper
    // from 0 up to it. One synchronous measure of one card on a user click —
    // not the per-mount read the observer above avoids.
    useLayoutEffect(() => {
        if (!isOpen || !openAnimationPendingRef.current) return;
        openAnimationPendingRef.current = false;
        const measuredContent = measuredContentRef.current;
        if (!measuredContent) return;
        runHeightTransition(0, Math.round(measuredContent.getBoundingClientRect().height));
    }, [isOpen, runHeightTransition]);

    // A subagent's final text IS the Task result, so the transcript's last
    // prose block and the RESULT section below it were the same bytes twice
    // (user report). The labelled RESULT wins; the transcript drops its copy.
    const normalizedResult = displayResult?.trim() ?? '';
    const renderParts = (subagentMessage: SubagentMessage, isLastRun: boolean) => {
        const parts = subagentMessage.message.parts;
        if (!parts || parts.length === 0) {
            return null;
        }

        // Same grouping the main agent's message renderer uses: consecutive
        // reasoning + tool parts fold into ONE ActivitySegment bubble (avatar
        // stack + "N tools used" + terse rows), text parts break the run and
        // render as prose. Keeps subagent activity pixel-identical to the
        // main agent's.
        type RenderGroup = { kind: 'activity'; items: ActivityItem[]; startIndex: number } | { kind: 'text'; text: string; index: number };
        const groups: RenderGroup[] = [];
        parts.forEach((p, idx) => {
            const isTool = p.type.startsWith('tool-');
            if (isTool || p.type === 'reasoning') {
                if (p.type === 'reasoning' && !(p as { text?: string }).text) return;
                const part = (isTool ? normalizeSubagentToolPart(p as SubagentToolPart, subagentMessage.isStreaming) : p) as ActivityItem['part'];
                const last = groups[groups.length - 1];
                if (last && last.kind === 'activity') {
                    last.items.push({ part, index: idx });
                } else {
                    groups.push({ kind: 'activity', items: [{ part, index: idx }], startIndex: idx });
                }
                return;
            }
            if (p.type === 'text' && (p as { text?: string }).text) {
                groups.push({ kind: 'text', text: (p as { text: string }).text, index: idx });
            }
        });

        const tail = groups[groups.length - 1];
        if (isLastRun && normalizedResult && tail?.kind === 'text' && tail.text.trim() === normalizedResult) {
            groups.pop();
        }

        return groups.map((group, gi) => {
            if (group.kind === 'text') {
                return (
                    <div key={`text-${group.index}`} className="text-sm">
                        <Response>{group.text}</Response>
                    </div>
                );
            }
            const segKey = `${subagentMessage.taskId}-activity-${group.startIndex}`;
            return (
                <ActivitySegment
                    key={segKey}
                    segmentKey={segKey}
                    messageId={subagentMessage.message.id}
                    items={group.items}
                    isLive={subagentMessage.isStreaming && gi === groups.length - 1}
                    holdOpen={subagentMessage.isStreaming || messageStreaming === true}
                    // The card badge is the alive cue in here — never two.
                    suppressOrb
                    summariesEnabled={false}
                    renderFullPart={({ part }) => <SubagentToolDetail part={part as SubagentToolPart} />}
                />
            );
        });
    };

    return (
        // data-subagent-task-id is the anchor the Crew panel jumps to. One
        // assistant message can host every subagent of a mission, so landing on
        // the message alone drops the reader at the same spot no matter which
        // run they clicked — indistinguishable from nothing happening.
        // overflow-clip (NOT hidden — hidden would create a scrollport and kill
        // the sticky header) is what rounds the header's opaque fill, and
        // it is the ONLY thing allowed to: this box clips its children at its
        // INNER curve (radius − border-width), so a child that also rounds
        // itself at the full radius pulls its fill away from the clip edge and
        // leaves a dark crescent in both top corners (user report, twice).
        // Keep the header's own corners square.
        <div ref={cardRef} className="my-3 w-full rounded-xl border overflow-clip" data-subagent-task-id={resumeTaskId || undefined}>
            <Collapsible open={isOpen} onOpenChange={handleOpenChange}>
                {/*
                 * The header pins to the top of the chat scroller while the card
                 * is passing through it. A subagent transcript runs far longer
                 * than a screen, so without this the only label saying WHICH
                 * subagent is working scrolls away and the reader is left staring
                 * at unattributed tool calls.
                 *
                 * `bg-background` is not decoration: a sticky header is drawn over
                 * the content sliding beneath it, so it needs an opaque fill. The
                 * page colour (not secondary) keeps the header reading as part of
                 * the outlined card instead of a grey patch stuck on it, and it is
                 * the same colour the card's transparent body shows, so a
                 * sub-pixel header height can never leave a contrasting seam
                 * between the fill and the card's bottom border (user report).
                 * The separator lives on the header (`border-b`, open only) so it
                 * stays put while pinned; closed, the card's own border is enough.
                 *
                 * Requires the message bubble to use `overflow-clip` rather than
                 * `overflow-hidden` (see MessageContent); `hidden` would make the
                 * bubble a scrollport and this would never move.
                 */}
                <CollapsibleTrigger
                    data-task-card-header
                    className={cn(
                        'group/thdr sticky top-0 z-10 flex w-full items-start gap-2.5 bg-background px-4 py-3 text-left transition-colors duration-150 hover:bg-[var(--activity-hover-bg)]',
                        isOpen && 'border-b'
                    )}
                >
                    {/* Same horizontal padding as the body (`p-4`) and the icon sits
                        in a `size-6` box: that is exactly the geometry of the
                        ActivitySegment header row inside, so the bot icon centres on
                        its avatar circle and the title starts on its label. */}
                    <span className="flex size-6 shrink-0 items-center justify-center">
                        <BotIcon className="size-4 text-muted-foreground" />
                    </span>
                    {/* One voice, one line: the title, then quiet metadata in the
                        same muted small text (who ran it, how it ended, how long).
                        No pills — a pill is a third typographic system in a row
                        that already has a bold title and an icon+text status, and
                        the tool count it carried is what the segment row right
                        underneath already says. The disclosure mark sits with the
                        words like every other activity header: hidden at rest
                        (the hover tint says the row is a button), rotated and
                        visible while open so the way back is obvious. Nothing
                        lives at the far edge of the row. */}
                    <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2.5 gap-y-1">
                        <span className="flex min-h-6 min-w-0 items-center gap-1.5">
                            <span className="font-medium text-sm break-all">{description}</span>
                            <ChevronDownIcon
                                aria-hidden
                                className={cn(
                                    'size-3.5 shrink-0 text-muted-foreground/60 transition-[opacity,transform] duration-150',
                                    isOpen && !closing ? 'rotate-180 opacity-100' : 'opacity-0 group-hover/thdr:opacity-100'
                                )}
                            />
                        </span>
                        <span className="flex min-h-6 items-center gap-2.5 text-xs text-muted-foreground/70">
                            {agentName && <span className="whitespace-nowrap">{agentName}</span>}
                            {getStatusBadge(part.state, isStreaming, asyncRunning || liveRunning)}
                            {durationLabel && <span className="whitespace-nowrap font-mono tabular-nums">{durationLabel}</span>}
                        </span>
                    </span>
                </CollapsibleTrigger>

                <div ref={heightWrapperRef}>
                    <CollapsibleContent>
                        <div ref={measuredContentRef}>
                            {/* Viewport-capped internal scroll: long subagent transcripts scroll
                                within the card instead of growing it unbounded (which made the
                                content effectively unscrollable inside the virtualized list).
                                No overscroll-behavior override: when the inner scroller hits its
                                top/bottom, the wheel gesture should chain to the thread scroll. */}
                            <div
                                ref={scrollAreaRef}
                                onScroll={handleScrollAreaScroll}
                                className={cn('p-4 max-h-[min(60vh,640px)] overflow-y-auto', CARD_CODE_BLOCK_CLASS)}
                            >
                                {/* One wrapper exactly as tall as the transcript: the scroll area
                                    itself may be held taller by the live height floor. */}
                                <div ref={scrollContentRef} className="space-y-2">
                                    {subagentMessages?.map((subagentMessage, index) => (
                                        <div
                                            key={subagentRunKey(subagentMessage)}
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
                                            {renderParts(subagentMessage, index === subagentMessages.length - 1)}
                                        </div>
                                    ))}

                                    {/* Final result. No rule between transcript and result — the
                                    card already draws its border and the header its own
                                    separator, a third line made the body read as stacked
                                    boxes. The label is the same quiet small text as the
                                    header's metadata, not a spaced-out uppercase caption
                                    (a fourth type scale in one card). Spacing alone marks
                                    the break, and only when there is a transcript above. */}
                                    {displayResult && part.state === 'output-available' && !displayError && !shouldHideResult && (
                                        <div className={cn('space-y-1.5', hasSubagentContent && 'mt-4')}>
                                            <h4 className="text-xs text-muted-foreground/70">{i18n.t('taskTool.result')}</h4>
                                            {/* No box around the markdown: a fenced result already draws
                                            its own bordered code block, and boxing that again stacked
                                            a rounded-xl card inside a rounded-md one (user report). The
                                            code block instead takes the card's own radius. */}
                                            <Response className={RESULT_MARKDOWN_CLASS}>{displayResult}</Response>
                                        </div>
                                    )}

                                    {displayError && part.state === 'output-available' && (
                                        <div className={cn('space-y-1.5', hasSubagentContent && 'mt-4')}>
                                            <h4 className="text-xs text-muted-foreground/70">{i18n.t('taskTool.errorLabel')}</h4>
                                            <div className="max-h-60 overflow-y-auto whitespace-pre-wrap rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive [overflow-wrap:anywhere]">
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
                                        !asyncRunning && <div className="text-sm text-muted-foreground/70 italic">{emptyOutputLabel}</div>}

                                    {/* Error output */}
                                    {part.state === 'output-error' && part.errorText && (
                                        <div className={cn('space-y-1.5', hasSubagentContent && 'mt-4')}>
                                            <h4 className="text-xs text-muted-foreground/70">{i18n.t('taskTool.errorLabel')}</h4>
                                            <div className="max-h-60 overflow-y-auto whitespace-pre-wrap rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive [overflow-wrap:anywhere]">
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
