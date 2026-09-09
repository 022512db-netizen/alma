import { memo, useEffect, useMemo, useRef } from 'react';
import i18n from '@/lib/i18n';
import type { DynamicToolUIPart, ToolUIPart, UIMessage } from 'ai';
import { isToolUIPart } from 'ai';

import { useParams } from 'react-router-dom';
import useSWR from 'swr';

import { cn } from '@/lib/utils';
import { newChatThreadManager as chatThreadManager, type ChatThreadWithMessages } from '@/lib/newChatThreads';
import type { BroadcastMessage } from '@/types/chat';

function formatDuration(ms: number): string {
    if (!Number.isFinite(ms) || ms < 0) return '';
    if (ms < 1000) return `${Math.round(ms)}ms`;
    const seconds = Math.floor(ms / 1000);
    const minutes = Math.floor(seconds / 60);
    if (minutes > 0) return `${minutes}m ${seconds % 60}s`;
    return `${seconds}s`;
}

function formatToolNameWithRelativePath(toolName: string): string {
    const match = toolName.match(/^(\w+)\s+(\/[^\s].*)$/);
    if (!match) return toolName;

    const [, action, absolutePath] = match;
    const artifactMatch = absolutePath.match(/(?:\/artifacts\/|\/workspaces\/)[^/]+\/(.+)$/);
    if (artifactMatch) return `${action} ${artifactMatch[1]}`;

    const parts = absolutePath.split('/').filter(Boolean);
    if (parts.length > 3) {
        return `${action} .../${parts.slice(-3).join('/')}`;
    }

    return toolName;
}

function isDynamicToolPart(part: unknown): part is DynamicToolUIPart {
    return typeof part === 'object' && part !== null && (part as { type?: unknown }).type === 'dynamic-tool';
}

function extractToolName(part: ToolUIPart | DynamicToolUIPart): string {
    if (part.type === 'dynamic-tool') {
        const raw = part.toolName;
        if (typeof raw === 'string' && raw) return formatToolNameWithRelativePath(raw);
        if (raw && typeof raw === 'object') {
            const obj = raw as Record<string, unknown>;
            if (typeof obj.name === 'string' && obj.name) return formatToolNameWithRelativePath(obj.name);
            if (typeof obj.id === 'string' && obj.id) return formatToolNameWithRelativePath(obj.id);
        }
        return 'dynamic-tool';
    }

    return part.type.replace(/^tool-/, '');
}

/** A call that has not settled yet — the one the user is currently waiting on. */
function isActiveState(state: ToolUIPart['state']): boolean {
    return state === 'input-streaming' || state === 'input-available';
}

function getToolStateLabel(state: ToolUIPart['state']): string {
    switch (state) {
        case 'input-streaming':
            return 'Running (streaming input)';
        case 'input-available':
            return 'Running';
        case 'output-available':
            return 'Success';
        case 'output-error':
            return 'Error';
        default:
            return state;
    }
}

function getToolStateClass(state: ToolUIPart['state']): string {
    switch (state) {
        case 'output-available':
            return 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 border-emerald-500/20';
        case 'output-error':
            return 'bg-red-500/10 text-red-600 dark:text-red-400 border-red-500/20';
        case 'input-streaming':
        case 'input-available':
            return 'bg-blue-500/10 text-blue-600 dark:text-blue-400 border-blue-500/20';
        default:
            return 'bg-muted text-muted-foreground border-border';
    }
}

const fetchThread = async (id: string): Promise<ChatThreadWithMessages | null> => {
    if (!id) return null;
    const thread = await chatThreadManager.getThread(id);
    return thread ?? null;
};

export const ToolRunsPanel = memo(function ToolRunsPanel({ className }: { className?: string }) {
    const { threadId } = useParams<{ threadId: string }>();

    const { data: currentThread, mutate } = useSWR(threadId ? `thread-tools-${threadId}` : null, () => fetchThread(threadId!), {
        revalidateOnFocus: false,
        revalidateOnReconnect: false,
        dedupingInterval: 1000,
        keepPreviousData: true,
    });

    // Subscribe to WebSocket events to keep tool runs updated in real-time
    const throttleTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    useEffect(() => {
        if (!threadId) return;

        const triggerRefresh = () => {
            mutate();
        };

        const throttledRefresh = () => {
            if (throttleTimerRef.current) return;
            throttleTimerRef.current = setTimeout(() => {
                throttleTimerRef.current = null;
                triggerRefresh();
            }, 1000);
        };

        const unsubscribe = chatThreadManager.addListener((message: BroadcastMessage) => {
            // Immediate refresh for structural changes
            if (message.type === 'message_added' || message.type === 'thread_updated' || message.type === 'generation_completed') {
                const data = message.data as { threadId?: string; id?: string };
                const msgThreadId = data.threadId || data.id;
                if (msgThreadId === threadId) {
                    triggerRefresh();
                }
                return;
            }

            // Throttled refresh for streaming deltas (tool state changes)
            if (message.type === 'message_delta') {
                const data = message.data as { threadId?: string };
                if (data.threadId === threadId) {
                    throttledRefresh();
                }
            }
        });

        return () => {
            unsubscribe();
            if (throttleTimerRef.current) {
                clearTimeout(throttleTimerRef.current);
                throttleTimerRef.current = null;
            }
        };
    }, [threadId, mutate]);

    const toolRuns = useMemo(() => {
        const messages = currentThread?.messages ?? [];
        const runs: Array<{
            messageId: string;
            toolCallId: string;
            toolName: string;
            state: ToolUIPart['state'];
            errorText?: string;
            startedAt?: number;
            durationMs?: number;
            inputText?: string;
        }> = [];

        for (const message of messages) {
            const uiMessage = message.message as UIMessage;
            const parts = uiMessage.parts || [];
            for (const part of parts) {
                if (!isToolUIPart(part) && !isDynamicToolPart(part)) continue;
                const toolPart = part as ToolUIPart | DynamicToolUIPart;
                const toolCallId = (toolPart as { toolCallId?: unknown }).toolCallId;
                if (typeof toolCallId !== 'string') continue;
                if (!toolCallId) continue;

                const startedAt = (toolPart as { startedAt?: unknown }).startedAt;
                const durationMs = (toolPart as { durationMs?: unknown }).durationMs;
                const input = 'input' in toolPart ? (toolPart as { input?: unknown }).input : undefined;
                const inputText = typeof input === 'string' ? input : input ? JSON.stringify(input) : undefined;

                runs.push({
                    messageId: message.id,
                    toolCallId,
                    toolName: extractToolName(toolPart),
                    state: (toolPart as ToolUIPart).state,
                    errorText: (toolPart as ToolUIPart).errorText,
                    startedAt: typeof startedAt === 'number' ? startedAt : undefined,
                    durationMs: typeof durationMs === 'number' ? durationMs : undefined,
                    inputText,
                });
            }
        }

        // Messages are walked oldest-first, which is the wrong way round for a
        // live status panel: it buried the call being run at the very bottom,
        // below every finished one, so the only row that is still changing was
        // the one you had to scroll to find. Newest first — and a call that has
        // not settled outranks a finished one, so concurrent runs cannot push
        // the active one under something that is already done.
        runs.reverse();
        return [...runs.filter(r => isActiveState(r.state)), ...runs.filter(r => !isActiveState(r.state))];
    }, [currentThread?.messages]);

    return (
        <div className={cn('h-full w-full flex flex-col', className)}>
            <div className="px-3 py-2 border-b border-border">
                <div className="text-sm font-medium">{i18n.t('toolRuns.title')}</div>
                <div className="text-xs text-muted-foreground">Per-call status from message parts (state/error/duration).</div>
            </div>

            <div className="flex-1 overflow-auto p-3">
                {toolRuns.length === 0 ? (
                    <div className="text-sm text-muted-foreground">No tool calls in this thread yet.</div>
                ) : (
                    <div className="space-y-2">
                        {toolRuns.map(run => (
                            <div key={run.toolCallId} className="rounded-lg border border-border bg-background/50 p-2">
                                <div className="flex items-center gap-2 justify-between">
                                    <div className="min-w-0">
                                        <div className="text-sm font-medium truncate">{run.toolName}</div>
                                        <div className="text-[11px] text-muted-foreground truncate">{run.toolCallId}</div>
                                    </div>
                                    <div className={cn('shrink-0 text-[11px] px-2 py-0.5 rounded-full border', getToolStateClass(run.state))}>
                                        {getToolStateLabel(run.state)}
                                    </div>
                                </div>

                                <div className="mt-2 flex flex-wrap gap-x-3 gap-y-1 text-[11px] text-muted-foreground">
                                    {typeof run.startedAt === 'number' ? <span>Start: {new Date(run.startedAt).toLocaleTimeString()}</span> : null}
                                    {typeof run.durationMs === 'number' ? <span>Duration: {formatDuration(run.durationMs)}</span> : null}
                                </div>

                                {run.inputText ? (
                                    <div className="mt-2 text-xs text-muted-foreground whitespace-pre-wrap break-words line-clamp-6">{run.inputText}</div>
                                ) : null}

                                {run.state === 'output-error' && run.errorText ? (
                                    <div className="mt-2 text-xs text-red-600 dark:text-red-400 whitespace-pre-wrap break-words">{run.errorText}</div>
                                ) : null}
                            </div>
                        ))}
                    </div>
                )}
            </div>
        </div>
    );
});
