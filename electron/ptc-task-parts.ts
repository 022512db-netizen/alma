export interface InjectedPartEntry {
    afterToolCallId?: string | null;
    part?: Record<string, unknown> | null;
}

export interface TaskSettlementRecord {
    status?: string;
    state?: string;
    result?: string;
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
    const failed = Boolean(taskRecord && (taskRecord.status === 'failed' || taskRecord.state === 'failed' || taskRecord.error));
    const output = taskRecord
        ? {
              taskId,
              status: failed ? 'failed' : 'completed',
              result: taskRecord.result || '',
              ...(taskRecord.error ? { error: String(taskRecord.error) } : {}),
          }
        : { taskId, status: 'completed' };

    const nextParts = (parts as Record<string, unknown>[]).map(part => {
        if (!part || typeof part !== 'object') return part;
        if (part.toolCallId !== parentToolCallId || part.state !== 'input-available') return part;
        changed = true;
        const startedAt = typeof part.executionStartedAt === 'number' ? part.executionStartedAt : undefined;
        const durationMs = startedAt !== undefined ? Math.max(0, nowMs - startedAt) : undefined;
        return {
            ...part,
            state: failed ? 'output-error' : 'output-available',
            output,
            ...(durationMs !== undefined ? { executionDurationMs: durationMs } : {}),
            ...(failed && taskRecord?.error ? { errorText: String(taskRecord.error) } : {}),
        };
    });

    return { changed, parts: nextParts };
}
