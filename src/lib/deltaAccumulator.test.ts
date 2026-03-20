import { describe, expect, test } from 'vitest';
import type { ChatMessage } from '@/types/chat';
import type { MessageDeltaPayload } from '@/types/streaming';
import { deltaAccumulator } from './deltaAccumulator';

function createMessage(suffix: string): ChatMessage {
    const timestamp = new Date('2026-03-20T00:00:00.000Z').toISOString();

    return {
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
}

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
});
