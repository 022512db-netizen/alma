import type { SubagentMessage } from '@/types/streaming';

export function parseTaskIdFromSubagentMessageId(subagentMessageId?: string | null): string | null {
    if (!subagentMessageId) {
        return null;
    }

    const match = /^subagent-(.+)-(\d+)$/.exec(subagentMessageId);
    return match?.[1] || null;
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

    const deduped = new Map<string, SubagentMessage>();
    for (const subagentMessage of subagentMessages.values()) {
        const matchesTaskId = taskId ? subagentMessage.taskId === taskId : false;
        const matchesToolCallId = parentToolCallId ? subagentMessage.parentToolCallId === parentToolCallId : false;
        if (!matchesTaskId && !matchesToolCallId) {
            continue;
        }

        deduped.set(subagentMessage.taskId, subagentMessage);
    }

    return Array.from(deduped.values()).sort((left, right) => {
        const timeDiff = getSubagentMessageStartTime(left) - getSubagentMessageStartTime(right);
        if (timeDiff !== 0) {
            return timeDiff;
        }

        return left.taskId.localeCompare(right.taskId);
    });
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
