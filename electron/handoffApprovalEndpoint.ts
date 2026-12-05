import { HANDOFF_APPROVAL_PATH } from '../shared/lib/handoffApprovals';
import { getPendingToolApprovals, respondToToolApproval } from './tool-approval';

/** Called only AFTER the E2E responder authenticates/decrypts a frame.
 * Deliberately not mounted on Express: arbitrary HTTP clients cannot approve tools.
 */
export function handleHandoffApprovalRequest(path: string, method: string, body?: Buffer): Response | null {
    if (path !== HANDOFF_APPROVAL_PATH) return null;
    if (method === 'GET') return Response.json(getPendingToolApprovals());
    if (method !== 'POST') return Response.json({ error: 'Method not allowed' }, { status: 405 });
    if (!body || body.byteLength > 16_384) return Response.json({ error: 'Invalid approval response' }, { status: 400 });
    let payload: unknown;
    try {
        payload = JSON.parse(body.toString('utf8'));
    } catch {
        return Response.json({ error: 'Invalid JSON' }, { status: 400 });
    }
    if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return Response.json({ error: 'Invalid approval response' }, { status: 400 });
    const { requestId, response } = payload as Record<string, unknown>;
    if (typeof requestId !== 'string' || !response || typeof response !== 'object' || Array.isArray(response))
        return Response.json({ error: 'Invalid approval response' }, { status: 400 });
    const { action, reason } = response as Record<string, unknown>;
    if (
        typeof action !== 'string' ||
        !['allow_once', 'allow_always', 'deny', 'deny_with_reason'].includes(action) ||
        (reason !== undefined && typeof reason !== 'string')
    )
        return Response.json({ error: 'Invalid approval action' }, { status: 400 });
    const ok = respondToToolApproval(requestId, { action: action as 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason', reason });
    return Response.json({ ok }, { status: ok ? 200 : 409 });
}
