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
