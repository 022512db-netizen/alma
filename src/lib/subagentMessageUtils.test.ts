import { describe, expect, test } from 'vitest';
import type { SubagentMessage } from '@/types/streaming';
import { collectTaskSubagentMessages, getLatestTaskSubagentMessage, parseTaskIdFromSubagentMessageId } from './subagentMessageUtils';

function createSubagentMessage(taskId: string, timestamp: number, parentToolCallId: string): SubagentMessage {
    return {
        taskId,
        isStreaming: false,
        parentMessageId: 'message-1',
        parentToolCallId,
        message: {
            id: `subagent-${taskId}-${timestamp}`,
            role: 'assistant',
            parts: [],
        },
    };
}

describe('parseTaskIdFromSubagentMessageId', () => {
    test('extracts the task id from a persisted subagent message id', () => {
        expect(parseTaskIdFromSubagentMessageId('subagent-task-123-1740000000000')).toBe('task-123');
    });

    test('returns null for invalid ids', () => {
        expect(parseTaskIdFromSubagentMessageId('message-1')).toBeNull();
        expect(parseTaskIdFromSubagentMessageId(undefined)).toBeNull();
    });
});

describe('collectTaskSubagentMessages', () => {
    test('returns all runs linked to the same task tool call in chronological order', () => {
        const first = createSubagentMessage('task-a', 100, 'tool-1');
        const second = createSubagentMessage('task-b', 200, 'tool-1');
        const unrelated = createSubagentMessage('task-c', 150, 'tool-2');
        const subagentMessages = new Map<string, SubagentMessage>([
            [first.taskId, first],
            [second.taskId, second],
            [unrelated.taskId, unrelated],
        ]);

        expect(
            collectTaskSubagentMessages(subagentMessages, {
                parentToolCallId: 'tool-1',
            }).map(message => message.taskId)
        ).toEqual(['task-a', 'task-b']);
    });

    test('getLatestTaskSubagentMessage prefers the newest matching run', () => {
        const first = createSubagentMessage('task-a', 100, 'tool-1');
        const second = createSubagentMessage('task-b', 200, 'tool-1');
        const subagentMessages = new Map<string, SubagentMessage>([
            [first.taskId, first],
            [second.taskId, second],
        ]);

        expect(
            getLatestTaskSubagentMessage(subagentMessages, {
                parentToolCallId: 'tool-1',
            })?.taskId
        ).toBe('task-b');
    });
});
