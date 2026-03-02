import { memo, useMemo } from 'react';
import type { DynamicToolUIPart, ToolUIPart, UIMessage } from 'ai';
import { isToolUIPart } from 'ai';

import { useParams } from 'react-router-dom';
import useSWR from 'swr';

import { cn } from '@/lib/utils';
import { newChatThreadManager as chatThreadManager, type ChatThreadWithMessages } from '@/lib/newChatThreads';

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

    const { data: currentThread } = useSWR(threadId ? `thread-tools-${threadId}` : null, () => fetchThread(threadId!), {
        revalidateOnFocus: false,
        revalidateOnReconnect: false,
        dedupingInterval: 1000,
        keepPreviousData: true,
    });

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

        return runs;
    }, [currentThread?.messages]);

    return (
        <div className={cn('h-full w-full flex flex-col', className)}>
            <div className="px-3 py-2 border-b border-border">
                <div className="text-sm font-medium">Tool Runs</div>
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
