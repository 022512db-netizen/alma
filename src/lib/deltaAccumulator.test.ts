import { afterEach, describe, expect, test } from 'vitest';
import type { ChatMessage } from '@/types/chat';
import type { MessageDeltaPayload } from '@/types/streaming';
import { deltaAccumulator } from './deltaAccumulator';

const createdMessageIds: string[] = [];

function createMessage(suffix: string): ChatMessage {
    const timestamp = new Date('2026-03-20T00:00:00.000Z').toISOString();

    const message: ChatMessage = {
        id: `message-${suffix}`,
        threadId: `thread-${suffix}`,
        message: {
            id: `ui-message-${suffix}`,
            role: 'assistant',
            parts: [
                {
                    type: 'text',
                    text: 'Hello',
                },
            ],
        },
        timestamp,
        createdAt: timestamp,
        updatedAt: timestamp,
        metadata: {} as ChatMessage['metadata'],
    };

    createdMessageIds.push(message.id);
    return message;
}

afterEach(() => {
    for (const messageId of createdMessageIds) {
        deltaAccumulator.cleanup(messageId);
    }
    createdMessageIds.length = 0;
});

describe('deltaAccumulator hydrateMessages', () => {
    test('continues applying deltas after hydrating persisted messages from a refreshed thread page', () => {
        const hydratedMessage = createMessage('refresh-hydration');
        const payload: MessageDeltaPayload = {
            messageId: hydratedMessage.id,
            threadId: hydratedMessage.threadId,
            deltas: [
                {
                    type: 'text_append',
                    messageId: hydratedMessage.id,
                    threadId: hydratedMessage.threadId,
                    seq: 1,
                    partIndex: 0,
                    partType: 'text',
                    text: ' world',
                },
            ],
        };

        deltaAccumulator.hydrateMessages([hydratedMessage]);

        const updated = deltaAccumulator.applyDeltas(payload);
        const textPart = updated?.message.parts?.[0];

        expect(textPart).toMatchObject({
            type: 'text',
            text: 'Hello world',
        });
    });

    test('returns null when a repeated non-streaming delta does not change accumulated state', () => {
        const hydratedMessage = createMessage('duplicate-delta');
        const payload: MessageDeltaPayload = {
            messageId: hydratedMessage.id,
            threadId: hydratedMessage.threadId,
            deltas: [
                {
                    type: 'text_append',
                    messageId: hydratedMessage.id,
                    threadId: hydratedMessage.threadId,
                    seq: 1,
                    partIndex: 0,
                    partType: 'text',
                    text: ' world',
                },
            ],
        };

        deltaAccumulator.hydrateMessage(hydratedMessage);

        expect(deltaAccumulator.applyDeltas(payload)?.message.parts?.[0]).toMatchObject({
            type: 'text',
            text: 'Hello world',
        });
        expect(deltaAccumulator.applyDeltas(payload)).toBeNull();
    });

    test('keeps large immutable tool output by reference while cloning mutable part fields', () => {
        const output = { stdout: 'x'.repeat(10_000) };
        const input = { command: 'printf x' };
        const message = createMessage('tool-output-reference');
        message.message.parts = [
            {
                type: 'tool-Bash',
                toolCallId: 'tool-call-1',
                state: 'output-available',
                input,
                output,
            },
        ] as ChatMessage['message']['parts'];

        deltaAccumulator.initMessage(message);

        const accumulated = deltaAccumulator.getMessage(message.id);
        const accumulatedPart = accumulated?.message.parts?.[0] as { input?: unknown; output?: unknown } | undefined;
        expect(accumulatedPart).toBeDefined();
        expect(accumulatedPart).not.toBe(message.message.parts?.[0]);
        expect(accumulatedPart?.input).not.toBe(input);
        expect(accumulatedPart?.output).toBe(output);
    });

    test('returns snapshots that do not expose mutable accumulator objects to React state', () => {
        const message = createMessage('react-snapshot');
        deltaAccumulator.initMessage(message);

        const accumulated = deltaAccumulator.getMessage(message.id);
        const snapshot = deltaAccumulator.getSnapshot(message.id);
        const accumulatedPart = accumulated?.message.parts?.[0] as { text?: string } | undefined;
        const snapshotPart = snapshot?.message.parts?.[0] as { text?: string } | undefined;

        expect(snapshot).not.toBe(accumulated);
        expect(snapshotPart).not.toBe(accumulatedPart);

        if (accumulatedPart) {
            accumulatedPart.text = 'mutated internally';
        }

        expect(snapshotPart?.text).toBe('Hello');
    });

    test('can clean up all accumulated messages for a completed thread', () => {
        const first = createMessage('cleanup-thread-a');
        const second = createMessage('cleanup-thread-b');
        second.threadId = first.threadId;

        deltaAccumulator.initMessage(first);
        deltaAccumulator.initMessage(second);
        deltaAccumulator.cleanupThread(first.threadId);

        expect(deltaAccumulator.getMessage(first.id)).toBeNull();
        expect(deltaAccumulator.getMessage(second.id)).toBeNull();
    });
});

/**
 * Regression: a chart widget sat on "no data" for the whole turn because the
 * delta stream could only carry STRING tool input. `data` is an array, so it
 * never reached the renderer until the post-turn DB refetch — even though the
 * tool's own row already showed as completed.
 */
describe('deltaAccumulator tool input (non-string args)', () => {
    test('part_update carries a whole non-string input value mid-stream', () => {
        const message = createMessage('chart-part-update');
        deltaAccumulator.hydrateMessages([message]);
        const applied = deltaAccumulator.applyDeltas({
            messageId: message.id,
            threadId: message.threadId,
            deltas: [
                {
                    type: 'part_add',
                    messageId: message.id,
                    threadId: message.threadId,
                    seq: 1,
                    part: { type: 'tool-barChart', toolCallId: 'call-1', state: 'input-streaming', input: {} },
                },
                {
                    type: 'tool_input_append',
                    messageId: message.id,
                    threadId: message.threadId,
                    seq: 2,
                    partIndex: 1,
                    inputKey: 'title',
                    text: 'Tool timings',
                },
                {
                    type: 'part_update',
                    messageId: message.id,
                    threadId: message.threadId,
                    seq: 3,
                    partIndex: 1,
                    toolCallId: 'call-1',
                    updates: { input: { title: 'Tool timings', data: [{ label: 'Bash', value: 12 }] } },
                },
            ],
        } as unknown as MessageDeltaPayload);
        const part = applied?.message.parts?.[1] as { input?: { title?: string; data?: unknown[] } };
        expect(part.input?.data).toEqual([{ label: 'Bash', value: 12 }]);
        expect(part.input?.title).toBe('Tool timings');
    });

    test('tool_output_set backfills the final input when the tool completes', () => {
        const message = createMessage('chart-output-backfill');
        deltaAccumulator.hydrateMessages([message]);
        const applied = deltaAccumulator.applyDeltas({
            messageId: message.id,
            threadId: message.threadId,
            deltas: [
                {
                    type: 'part_add',
                    messageId: message.id,
                    threadId: message.threadId,
                    seq: 1,
                    part: { type: 'tool-pieChart', toolCallId: 'call-2', state: 'input-streaming', input: {} },
                },
                {
                    type: 'tool_output_set',
                    messageId: message.id,
                    threadId: message.threadId,
                    seq: 2,
                    partIndex: 1,
                    state: 'output-available',
                    output: { ok: true },
                    input: { title: 'Tool mix', data: [{ label: 'Bash', value: 9 }] },
                },
            ],
        } as unknown as MessageDeltaPayload);
        const part = applied?.message.parts?.[1] as { state?: string; input?: { data?: unknown[] } };
        expect(part.state).toBe('output-available');
        expect(part.input?.data).toEqual([{ label: 'Bash', value: 9 }]);
    });

    test('a stored snapshot repairs input the delta stream never carried', () => {
        const message = createMessage('chart-sync-repair');
        deltaAccumulator.hydrateMessages([message]);
        deltaAccumulator.applyDeltas({
            messageId: message.id,
            threadId: message.threadId,
            deltas: [
                {
                    type: 'part_add',
                    messageId: message.id,
                    threadId: message.threadId,
                    seq: 1,
                    part: { type: 'tool-barChart', toolCallId: 'call-3', state: 'input-streaming', input: { title: 'T' } },
                },
            ],
        } as unknown as MessageDeltaPayload);

        const stored: ChatMessage = JSON.parse(JSON.stringify(message));
        stored.message.parts = [
            { type: 'text', text: 'Hello' },
            {
                type: 'tool-barChart',
                toolCallId: 'call-3',
                state: 'output-available',
                input: { title: 'T', data: [{ label: 'Skill', value: 3 }] },
                output: { ok: true },
            },
        ] as ChatMessage['message']['parts'];
        deltaAccumulator.syncMessage(stored);

        const part = deltaAccumulator.getMessage(message.id)?.message.parts?.[1] as { input?: { data?: unknown[] } };
        expect(part.input?.data).toEqual([{ label: 'Skill', value: 3 }]);
    });
});
