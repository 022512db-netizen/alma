import { parseModelString } from '../model-utils';

export type ResumeModelCandidate = {
    modelString: string;
    providerId: string;
    modelId: string;
    fromOriginalTask: boolean;
};

/**
 * Matches a parent assistant message's Task/Agent tool part regardless of
 * whether it was persisted as a static (`tool-Task` / `tool-Agent`) or
 * dynamic (`dynamic-tool`) part.
 */
export function isTaskToolPartRecord(part: Record<string, unknown>): boolean {
    if (part.type === 'tool-Task' || part.type === 'tool-Agent') {
        return true;
    }
    return part.type === 'dynamic-tool' && (part.toolName === 'Task' || part.toolName === 'Agent');
}

/**
 * Find the toolCallId of the Task/Agent part in `parts` whose output names
 * `taskId` (either camelCase `taskId` or snake_case `task_id`).
 */
export function findTaskToolCallIdInParts(parts: unknown[] | undefined, taskId: string): string | null {
    if (!Array.isArray(parts) || !taskId) return null;
    for (const part of parts) {
        if (!part || typeof part !== 'object') continue;
        const partRecord = part as Record<string, unknown>;
        if (!isTaskToolPartRecord(partRecord)) continue;

        const output = partRecord.output;
        const outputRecord = output && typeof output === 'object' ? (output as Record<string, unknown>) : null;
        if (outputRecord && (outputRecord.taskId === taskId || outputRecord.task_id === taskId) && typeof partRecord.toolCallId === 'string') {
            return partRecord.toolCallId;
        }
    }
    return null;
}

/**
 * Match a bare/unprefixed model string (e.g. `claude-sonnet-4-6` or alias
 * `sonnet`/`opus`/`haiku`) against the list of enabled `providerId:modelId`
 * strings (which includes OAuth/subscription/ACP/plugin providers whose
 * database rows may not have a literal API key).
 */
export function matchUnprefixedInEnabledModels(bareModel: string, enabledModels: string[]): string | null {
    const trimmed = bareModel.trim();
    if (!trimmed) return null;
    const lower = trimmed.toLowerCase();

    // 1. Exact modelId match
    for (const entry of enabledModels) {
        const parsed = parseModelString(entry);
        if (parsed && parsed.modelId.toLowerCase() === lower) {
            return entry;
        }
    }

    // 2. Common short alias / substring match (e.g. "sonnet", "opus", "haiku")
    for (const entry of enabledModels) {
        const parsed = parseModelString(entry);
        if (parsed && parsed.modelId.toLowerCase().includes(lower)) {
            return entry;
        }
    }

    return null;
}

/**
 * Build an ordered, deduplicated list of `providerId:modelId` candidates for
 * resuming a subagent task:
 *   1. originalTask.model (prefixed or resolved unprefixed)
 *   2. thread.model (prefixed or resolved unprefixed)
 *   3. fallbackModel (e.g. resolveAutomatedTurnModel: chat.defaultModel -> recent -> first enabled)
 */
export function resolveResumeModelCandidates(inputs: {
    originalTaskModel?: string | null;
    threadModel?: string | null;
    fallbackModel?: string | null;
    resolveUnprefixed: (modelId: string) => string | null;
    enabledModels?: string[];
}): ResumeModelCandidate[] {
    const out: ResumeModelCandidate[] = [];
    const seen = new Set<string>();
    const enabled = inputs.enabledModels ?? [];

    const add = (raw: string | null | undefined, fromOriginalTask: boolean) => {
        if (typeof raw !== 'string') return;
        const trimmed = raw.trim();
        if (!trimmed) return;

        let candidate: string | null = parseModelString(trimmed) ? trimmed : null;
        if (!candidate) {
            candidate = inputs.resolveUnprefixed(trimmed) || matchUnprefixedInEnabledModels(trimmed, enabled);
        }
        if (!candidate) return;

        const parsed = parseModelString(candidate);
        if (!parsed || seen.has(candidate)) return;
        seen.add(candidate);
        out.push({
            modelString: candidate,
            providerId: parsed.providerId,
            modelId: parsed.modelId,
            fromOriginalTask,
        });
    };

    add(inputs.originalTaskModel, true);
    add(inputs.threadModel, false);
    add(inputs.fallbackModel, false);
    return out;
}

/**
 * Fallback transcript builder when neither disk JSONL nor in-memory
 * `task.messages` are available: extracts text & tool calls from persisted
 * subagent rows in `chat_messages`.
 */
export function extractSubagentDbTranscriptMessages(
    subagentMessages: Array<{
        message: { id?: string; role?: string; parts?: unknown[] };
        createdAt?: string | null;
        metadata?: { subagentTaskId?: unknown } | null;
    }>,
    taskId: string,
    parseTaskIdFromMessageId: (id: string) => string | null
): Array<{ role: string; content: string; timestamp?: string }> {
    const out: Array<{ role: string; content: string; timestamp?: string }> = [];
    for (const row of subagentMessages) {
        const metaTaskId = typeof row.metadata?.subagentTaskId === 'string' ? row.metadata.subagentTaskId : null;
        const inferred = metaTaskId || (row.message.id ? parseTaskIdFromMessageId(row.message.id) : null);
        if (inferred !== taskId) continue;

        const parts = Array.isArray(row.message.parts) ? row.message.parts : [];
        const chunks: string[] = [];
        for (const rawPart of parts) {
            if (!rawPart || typeof rawPart !== 'object') continue;
            const p = rawPart as Record<string, unknown>;
            if (p.type === 'text' && typeof p.text === 'string' && p.text.trim()) {
                chunks.push(p.text.trim());
            } else if ((typeof p.type === 'string' && p.type.startsWith('tool-')) || p.type === 'dynamic-tool') {
                const name = p.type === 'dynamic-tool' ? String(p.toolName || 'tool') : String(p.type).slice(5);
                const state = typeof p.state === 'string' ? p.state : '';
                const input = p.input !== undefined ? JSON.stringify(p.input).slice(0, 300) : '';
                const err = typeof p.errorText === 'string' && p.errorText ? ` error=${p.errorText}` : '';
                chunks.push(`[tool:${name} ${state}] ${input}${err}`.trim());
            }
        }
        if (chunks.length > 0) {
            out.push({
                role: row.message.role || 'assistant',
                content: chunks.join('\n'),
                timestamp: row.createdAt ?? undefined,
            });
        }
    }
    return out;
}
