import { HANDOFF_APPROVAL_WS_PATH, type HandoffApprovalRequest, type HandoffApprovalDecision, type HandoffApprovalEvent } from '@/lib/handoffApprovals';
import type { APIClient } from '@/services/apiClient';
import { createConnectedPendingBridge, type PendingSocket } from './pendingBridge';

type Bridge = NonNullable<Window['toolApprovalDialog']>;
export function createConnectedApprovalBridge(
    client: Pick<APIClient, 'getHandoffToolApprovals' | 'respondToHandoffToolApproval'>,
    createSocket: () => PendingSocket,
    reportError?: (error: unknown) => void
): { bridge: Bridge; close: () => void } {
    return createConnectedPendingBridge<HandoffApprovalRequest, HandoffApprovalDecision, Parameters<Bridge['respond']>[1]>(
        {
            getPending: () => client.getHandoffToolApprovals(),
            respond: (id, response) =>
                client.respondToHandoffToolApproval(id, typeof response === 'boolean' ? { action: response ? 'allow_once' : 'deny' } : response),
        },
        createSocket,
        data => {
            if (!data || typeof data !== 'object') return null;
            const event = data as HandoffApprovalEvent;
            return event.type === 'show' || (event.type === 'resolved' && typeof event.decision?.approved === 'boolean') ? event : null;
        },
        reportError
    );
}

export function installConnectedApprovalBridge(client: APIClient, baseURL: string): void {
    const { bridge, close } = createConnectedApprovalBridge(client, () => new WebSocket(`${baseURL.replace(/^http/, 'ws')}${HANDOFF_APPROVAL_WS_PATH}`));
    window.toolApprovalDialog = bridge;
    window.addEventListener('pagehide', close, { once: true });
}
