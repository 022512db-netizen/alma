export interface InjectedPartEntry {
    afterToolCallId?: string | null;
    part?: Record<string, unknown> | null;
}

export interface TaskSettlementRecord {
    status?: string;
    state?: string;
    result?: string | Pick<import('./tools/taskManager').TaskResult, 'success' | 'result' | 'error'>;
    error?: unknown;
}

/**
 * Reuse an explicit toolCallId when an external ACP client invokes Task/Agent
 * directly, so native inline subagent cards attach to the caller's tool call.
 */
export function extractExternalTaskToolCallId(toolName: string, args: unknown): string | undefined {
    if (toolName !== 'Task' && toolName !== 'Agent') return undefined;
    if (!args || typeof args !== 'object') return undefined;
    const raw = (args as { toolCallId?: unknown }).toolCallId;
    if (typeof raw !== 'string') return undefined;
    const trimmed = raw.trim();
    return trimmed ? trimmed : undefined;
}

/**
 * 解析外部 Task/Agent 调用的 toolCallId：args 携带时原样复用；
 * 仅在非 session、非 goPtc、非 cli 且来源为 acp-native-task 时回退到 context.toolCallId。
 */
export function resolveExternalTaskToolCallId(
    toolName: string,
    args: unknown,
    context: unknown,
    ctx: { threadId?: string; source?: string },
    isSessionOrGoPtc: boolean
): string | undefined {
    const fromArgs = extractExternalTaskToolCallId(toolName, args);
    if (fromArgs) return fromArgs;
    if (isSessionOrGoPtc || !ctx.threadId?.trim() || ctx.threadId === 'cli' || ctx.source !== 'acp-native-task') {
        return undefined;
    }
    return extractExternalTaskToolCallId(toolName, context);
}

/**
 * Merge injected tool parts into a message's parts array: update an existing
 * part with the same toolCallId in place, or insert before the first non-empty
 * text part so the main assistant reply stays anchored at the bottom.
 */
export function mergeInjectedParts(existingParts: unknown, injections: readonly InjectedPartEntry[]): Record<string, unknown>[] {
    const base = Array.isArray(existingParts) ? [...(existingParts as Record<string, unknown>[])] : [];
    if (!Array.isArray(injections) || injections.length === 0) return base;

    for (const entry of injections) {
        const part = entry?.part;
        if (!part || typeof part !== 'object') continue;
        const toolCallId = typeof part.toolCallId === 'string' ? part.toolCallId : '';
        const existingIdx = toolCallId ? base.findIndex(item => item && typeof item === 'object' && item.toolCallId === toolCallId) : -1;
        if (existingIdx >= 0) {
            const previous = base[existingIdx];
            if (previous.type === 'tool-Task' && part.state === 'input-available' &&
                (previous.state === 'output-available' || previous.state === 'output-error')) continue;
            base[existingIdx] = { ...part };
            continue;
        }
        const firstTextIdx = base.findIndex(
            item => item && typeof item === 'object' && item.type === 'text' && typeof item.text === 'string' && item.text.trim() !== ''
        );
        if (firstTextIdx >= 0) {
            base.splice(firstTextIdx, 0, { ...part });
        } else {
            base.push({ ...part });
        }
    }

    return base;
}

/**
 * Settle an in-flight `ptc-Task-*` tool part when its subagent stream completes.
 */
export function settlePtcTaskCardParts(
    parts: unknown,
    parentToolCallId: string,
    taskId: string | undefined,
    taskRecord: TaskSettlementRecord | null | undefined,
    nowMs = Date.now()
): { changed: boolean; parts: Record<string, unknown>[] } {
    if (!parentToolCallId.startsWith('ptc-Task-') || !Array.isArray(parts)) {
        return { changed: false, parts: Array.isArray(parts) ? (parts as Record<string, unknown>[]) : [] };
    }

    let changed = false;
    const taskStatus = taskRecord?.status ?? taskRecord?.state;
    const nested = typeof taskRecord?.result === 'object' ? taskRecord.result : undefined;
    const error = nested?.error ?? taskRecord?.error;
    if (!taskRecord || (!nested && !error && taskStatus !== 'completed' && taskStatus !== 'failed')) {
        return { changed: false, parts: parts as Record<string, unknown>[] };
    }
    const failed = taskStatus === 'failed' || nested?.success === false || Boolean(error);
    const output = {
        taskId,
        status: failed ? 'failed' : 'completed',
        result: typeof taskRecord.result === 'string' ? taskRecord.result : nested?.result ?? '',
        ...(error ? { error: String(error) } : {}),
    };

    const nextParts = (parts as Record<string, unknown>[]).map(part => {
        if (!part || typeof part !== 'object') return part;
        if (part.type !== 'tool-Task' || part.toolCallId !== parentToolCallId || part.state !== 'input-available') return part;
        changed = true;
        const startedAt = typeof part.executionStartedAt === 'number' ? part.executionStartedAt : undefined;
        const durationMs = startedAt !== undefined ? Math.max(0, nowMs - startedAt) : undefined;
        return {
            ...part,
            state: failed ? 'output-error' : 'output-available',
            output,
            ...(durationMs !== undefined ? { executionDurationMs: durationMs } : {}),
            ...(failed && error ? { errorText: String(error) } : {}),
        };
    });

    return { changed, parts: nextParts };
}
