import { HANDOFF_QUESTION_WS_PATH, type HandoffQuestionRequest, type HandoffQuestionResolution, type HandoffQuestionResponse } from '@/lib/handoffQuestions';
import type { APIClient } from '@/services/apiClient';
import { createConnectedPendingBridge, type PendingSocket, type PendingEvent } from './pendingBridge';

export function createConnectedQuestionBridge(
    client: Pick<APIClient, 'getHandoffUserQuestions' | 'respondToHandoffUserQuestion'>,
    createSocket: () => PendingSocket
) {
    return createConnectedPendingBridge<HandoffQuestionRequest, HandoffQuestionResolution, HandoffQuestionResponse>(
        { getPending: () => client.getHandoffUserQuestions(), respond: (id, answer) => client.respondToHandoffUserQuestion(id, answer) },
        createSocket,
        data => {
            if (!data || typeof data !== 'object') return null;
            const event = data as PendingEvent<HandoffQuestionRequest, HandoffQuestionResolution>;
            if (event.type === 'show' && Array.isArray(event.request?.questions)) return event;
            if (event.type === 'resolved' && ['accept', 'decline', 'cancel'].includes(event.decision?.action)) return event;
            return null;
        }
    );
}
export function installConnectedQuestionBridge(client: APIClient, baseURL: string): void {
    const { bridge, close } = createConnectedQuestionBridge(client, () => new WebSocket(`${baseURL.replace(/^http/, 'ws')}${HANDOFF_QUESTION_WS_PATH}`));
    window.userQuestionDialog = bridge;
    window.addEventListener('pagehide', close, { once: true });
}
