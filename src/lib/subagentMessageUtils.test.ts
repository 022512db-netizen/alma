import { describe, expect, test } from 'vitest';
import type { UIMessage } from 'ai';
import type { SubagentMessage } from '@/types/streaming';
import {
    collectTaskSubagentMessages,
    collectTaskToolAnchors,
    getLatestTaskSubagentMessage,
    parseTaskIdFromSubagentMessageId,
    sliceSubagentMessagesByOwner,
    type TaskToolAnchors,
} from './subagentMessageUtils';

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

describe('collectTaskSubagentMessages with a resumed agent', () => {
    // `Task resume: <id>` keeps the taskId but runs under a new Task call.
    const finished = { ...createSubagentMessage('task-a', 100, 'tool-1'), isStreaming: false };
    const resumed = { ...createSubagentMessage('task-a', 200, 'tool-2'), isStreaming: true };
    const subagentMessages = new Map<string, SubagentMessage>([
        [finished.message.id, finished],
        [resumed.message.id, resumed],
    ]);

    test('the finished card keeps its own run instead of the live resumed one', () => {
        expect(collectTaskSubagentMessages(subagentMessages, { taskId: 'task-a', parentToolCallId: 'tool-1' })).toEqual([finished]);
    });

    test('the resuming card shows the resumed run only', () => {
        expect(collectTaskSubagentMessages(subagentMessages, { taskId: 'task-a', parentToolCallId: 'tool-2' })).toEqual([resumed]);
        expect(collectTaskSubagentMessages(subagentMessages, { parentToolCallId: 'tool-2' })).toEqual([resumed]);
    });

    test('a card whose call id matches no run falls back to the newest run of its task', () => {
        expect(collectTaskSubagentMessages(subagentMessages, { taskId: 'task-a', parentToolCallId: 'tool-x' })).toEqual([resumed]);
    });

    test('slices keep both runs of the task', () => {
        const slices = sliceSubagentMessagesByOwner(subagentMessages, ['message-1'], () => ({ toolCallIds: ['tool-1', 'tool-2'], taskIds: ['task-a'] }));
        expect(slices.get('message-1')?.size).toBe(2);
    });
});

describe('sliceSubagentMessagesByOwner', () => {
    const taskPart = (toolCallId: string, taskId?: string) =>
        ({
            type: 'tool-Task',
            toolCallId,
            state: taskId ? 'output-available' : 'input-available',
            input: {},
            output: taskId ? { taskId } : undefined,
        }) as never;
    const messageWithParts = (id: string, parts: unknown[]): UIMessage => ({ id, role: 'assistant', parts: parts as UIMessage['parts'] });

    test('collectTaskToolAnchors reads Task toolCallIds and output taskIds, null without Task parts', () => {
        expect(
            collectTaskToolAnchors(
                messageWithParts('m', [
                    { type: 'text', text: 'hi' },
                    { type: 'tool-Bash', toolCallId: 'b' },
                ])
            )
        ).toBeNull();
        expect(collectTaskToolAnchors(messageWithParts('m', [taskPart('call-1'), taskPart('call-2', 'task-2')]))).toEqual({
            toolCallIds: ['call-1', 'call-2'],
            taskIds: ['task-2'],
        });
        expect(collectTaskToolAnchors(messageWithParts('m', [{ type: 'dynamic-tool', toolName: { id: 'Task' }, toolCallId: 'dyn' }]))).toEqual({
            toolCallIds: ['dyn'],
            taskIds: [],
        });
    });

    test('routes each subagent to the message owning its Task part, by toolCallId, taskId, or parentMessageId', () => {
        const anchors = new Map<string, TaskToolAnchors | null>([
            ['m1', { toolCallIds: ['call-a'], taskIds: [] }],
            ['m2', { toolCallIds: ['call-b'], taskIds: ['task-b'] }],
            ['m3', null],
        ]);
        const byToolCall = { ...createSubagentMessage('task-a', 1, 'call-a'), parentMessageId: '' };
        const byTaskId = { ...createSubagentMessage('task-b', 2, 'call-missing'), parentMessageId: '' };
        const byParent = { ...createSubagentMessage('task-c', 3, 'call-unknown'), parentMessageId: 'm3' };
        const orphan = { ...createSubagentMessage('task-d', 4, 'call-nowhere'), parentMessageId: 'gone' };
        const map = new Map([byToolCall, byTaskId, byParent, orphan].map(s => [s.taskId, s] as const));

        const slices = sliceSubagentMessagesByOwner(map, anchors.keys(), id => anchors.get(id) ?? null);

        expect([...slices.keys()].sort()).toEqual(['m1', 'm2', 'm3']);
        expect(slices.get('m1')?.get(byToolCall.message.id)).toBe(byToolCall);
        expect(slices.get('m2')?.get(byTaskId.message.id)).toBe(byTaskId);
        expect(slices.get('m3')?.get(byParent.message.id)).toBe(byParent);
        expect(collectTaskSubagentMessages(slices.get('m1'), { parentToolCallId: 'call-a' })).toEqual([byToolCall]);
    });

    test('a slice keeps its identity while its entries are unchanged, so untouched cards can bail out of memo()', () => {
        const anchors = new Map<string, TaskToolAnchors | null>([
            ['m1', { toolCallIds: ['call-a'], taskIds: [] }],
            ['m2', { toolCallIds: ['call-b'], taskIds: [] }],
        ]);
        const anchorsOf = (id: string) => anchors.get(id) ?? null;
        const a = createSubagentMessage('task-a', 1, 'call-a');
        const b1 = createSubagentMessage('task-b', 2, 'call-b');
        const first = sliceSubagentMessagesByOwner(
            new Map([
                [a.taskId, a],
                [b1.taskId, b1],
            ]),
            anchors.keys(),
            anchorsOf
        );

        // A delta on task-b produces a new SubagentMessage object for b only.
        const b2 = { ...b1, message: { ...b1.message } };
        const second = sliceSubagentMessagesByOwner(
            new Map([
                [a.taskId, a],
                [b2.taskId, b2],
            ]),
            anchors.keys(),
            anchorsOf,
            first
        );

        expect(second.get('m1')).toBe(first.get('m1'));
        expect(second.get('m2')).not.toBe(first.get('m2'));
        expect(second.get('m2')?.get(b2.message.id)).toBe(b2);
    });

    test('an empty thread map yields no slices', () => {
        expect(sliceSubagentMessagesByOwner(undefined, ['m1'], () => null).size).toBe(0);
        expect(sliceSubagentMessagesByOwner(new Map(), ['m1'], () => null).size).toBe(0);
    });
});
