import type { UIMessage } from 'ai';
import type { SubagentMessage } from '@/types/streaming';

export function parseTaskIdFromSubagentMessageId(subagentMessageId?: string | null): string | null {
    if (!subagentMessageId) {
        return null;
    }

    const match = /^subagent-(.+)-(\d+)$/.exec(subagentMessageId);
    return match?.[1] || null;
}

/**
 * The key a subagent RUN is stored under: its subagentMessageId. Never the
 * taskId — a resumed agent keeps its taskId across Task calls, and keying by
 * it let the resumed run overwrite (and impersonate) the finished one.
 */
export function subagentRunKey(subagentMessage: SubagentMessage): string {
    return subagentMessage.message.id || subagentMessage.taskId;
}

function getSubagentMessageStartTime(subagentMessage: SubagentMessage): number {
    const messageId = subagentMessage.message.id;
    const match = /^subagent-(.+)-(\d+)$/.exec(messageId);
    if (!match) {
        return 0;
    }

    const timestamp = Number(match[2]);
    return Number.isFinite(timestamp) ? timestamp : 0;
}

export function collectTaskSubagentMessages(
    subagentMessages: Map<string, SubagentMessage> | undefined,
    options: {
        taskId?: string | null;
        parentToolCallId?: string | null;
    }
): SubagentMessage[] {
    if (!subagentMessages || subagentMessages.size === 0) {
        return [];
    }

    const { taskId, parentToolCallId } = options;
    if (!taskId && !parentToolCallId) {
        return [];
    }

    // Runs started by THIS Task call win outright. A resumed agent keeps its
    // taskId, so matching by taskId alone put the live resumed run into the
    // earlier, finished card as well. taskId stays the fallback for a card
    // whose call id never reached the run (rewritten/missing toolCallId).
    const byToolCall = new Map<string, SubagentMessage>();
    const byTaskId = new Map<string, SubagentMessage>();
    for (const subagentMessage of subagentMessages.values()) {
        if (parentToolCallId && subagentMessage.parentToolCallId === parentToolCallId) {
            byToolCall.set(subagentRunKey(subagentMessage), subagentMessage);
        } else if (taskId && subagentMessage.taskId === taskId) {
            byTaskId.set(subagentRunKey(subagentMessage), subagentMessage);
        }
    }
    const deduped = byToolCall.size > 0 ? byToolCall : latestRunPerTask(byTaskId);

    return Array.from(deduped.values()).sort((left, right) => {
        const timeDiff = getSubagentMessageStartTime(left) - getSubagentMessageStartTime(right);
        if (timeDiff !== 0) {
            return timeDiff;
        }

        return left.taskId.localeCompare(right.taskId);
    });
}

/** taskId-only matches: keep one run per task, the newest (the pre-run-key behaviour). */
function latestRunPerTask(runs: Map<string, SubagentMessage>): Map<string, SubagentMessage> {
    const latest = new Map<string, SubagentMessage>();
    for (const run of runs.values()) {
        const current = latest.get(run.taskId);
        if (!current || getSubagentMessageStartTime(run) >= getSubagentMessageStartTime(current)) latest.set(run.taskId, run);
    }
    return latest;
}

export function getLatestTaskSubagentMessage(
    subagentMessages: Map<string, SubagentMessage> | undefined,
    options: {
        taskId?: string | null;
        parentToolCallId?: string | null;
    }
): SubagentMessage | undefined {
    const matches = collectTaskSubagentMessages(subagentMessages, options);
    return matches[matches.length - 1];
}

// ---------------------------------------------------------------------------
// Per-message slicing
//
// ChatLayout keeps ONE Map<taskId, SubagentMessage> for the thread. Handing
// that Map to every memoized ChatMessageCard meant each subagent delta flush
// (a new Map identity) re-rendered every visible card — with several
// subagents streaming in parallel that alone saturated the main thread. The
// list instead hands each card only the subagents that belong to it, and the
// slice keeps its identity while none of its entries changed, so unaffected
// cards bail out in memo().
// ---------------------------------------------------------------------------

/** How a message's Task tool parts are addressed by subagent entries. */
export interface TaskToolAnchors {
    /** toolCallIds of Task tool parts (matched by `parentToolCallId`). */
    toolCallIds: string[];
    /** `output.taskId` of Task tool parts that already have one (matched by `taskId`). */
    taskIds: string[];
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null;
}

/**
 * Resolve the tool name of a tool part. Mirrors ChatMessageCard's
 * extractRawToolName: some providers hand toolName over as {id, name}.
 */
function readToolPartName(part: Record<string, unknown>): string | undefined {
    const type = part.type;
    if (typeof type !== 'string') return undefined;
    if (type === 'dynamic-tool') {
        const raw = part.toolName;
        if (typeof raw === 'string') return raw;
        if (isRecord(raw)) {
            if (typeof raw.name === 'string') return raw.name;
            if (typeof raw.id === 'string') return raw.id;
        }
        return undefined;
    }
    if (type.startsWith('tool-')) return type.slice('tool-'.length);
    return undefined;
}

/** Collect the anchors of every Task tool part in a message; null when there are none. */
export function collectTaskToolAnchors(message: UIMessage): TaskToolAnchors | null {
    let anchors: TaskToolAnchors | null = null;
    for (const rawPart of message.parts ?? []) {
        const part: unknown = rawPart;
        if (!isRecord(part) || readToolPartName(part) !== 'Task') continue;
        anchors ??= { toolCallIds: [], taskIds: [] };
        if (typeof part.toolCallId === 'string') anchors.toolCallIds.push(part.toolCallId);
        const output = part.output;
        if (isRecord(output) && typeof output.taskId === 'string') anchors.taskIds.push(output.taskId);
    }
    return anchors;
}

/**
 * Split the thread-wide subagent map into one Map per owning message id.
 *
 * Ownership is resolved the same way the card matches (`parentToolCallId`
 * against the message's Task toolCallIds, or `taskId` against a Task output),
 * with `parentMessageId` as the fallback for entries that predate a loaded
 * Task part. Entries with no resolvable owner are dropped: nothing could
 * render them anyway.
 *
 * `anchorsOf` lets the caller cache per-message anchor scans (messages are
 * immutable objects; only the streaming one changes identity), and `previous`
 * lets an unchanged slice keep its identity across recomputation.
 */
export function sliceSubagentMessagesByOwner(
    subagentMessages: Map<string, SubagentMessage> | undefined,
    messageIds: Iterable<string>,
    anchorsOf: (messageId: string) => TaskToolAnchors | null,
    previous?: Map<string, Map<string, SubagentMessage>>
): Map<string, Map<string, SubagentMessage>> {
    const result = new Map<string, Map<string, SubagentMessage>>();
    if (!subagentMessages || subagentMessages.size === 0) return result;

    const ownerByToolCallId = new Map<string, string>();
    const ownerByTaskId = new Map<string, string>();
    const knownMessageIds = new Set<string>();
    for (const messageId of messageIds) {
        knownMessageIds.add(messageId);
        const anchors = anchorsOf(messageId);
        if (!anchors) continue;
        for (const toolCallId of anchors.toolCallIds) ownerByToolCallId.set(toolCallId, messageId);
        for (const taskId of anchors.taskIds) ownerByTaskId.set(taskId, messageId);
    }

    for (const subagent of subagentMessages.values()) {
        const owner =
            (subagent.parentToolCallId && ownerByToolCallId.get(subagent.parentToolCallId)) ||
            ownerByTaskId.get(subagent.taskId) ||
            (knownMessageIds.has(subagent.parentMessageId) ? subagent.parentMessageId : undefined);
        if (!owner) continue;
        let slice = result.get(owner);
        if (!slice) {
            slice = new Map();
            result.set(owner, slice);
        }
        slice.set(subagentRunKey(subagent), subagent);
    }

    if (previous) {
        for (const [messageId, slice] of result) {
            const prior = previous.get(messageId);
            if (!prior || prior.size !== slice.size) continue;
            let same = true;
            for (const [runKey, subagent] of slice) {
                if (prior.get(runKey) !== subagent) {
                    same = false;
                    break;
                }
            }
            if (same) result.set(messageId, prior);
        }
    }

    return result;
}
