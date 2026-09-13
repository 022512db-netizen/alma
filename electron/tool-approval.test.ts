import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
const mocks = vi.hoisted(() => ({ windows: vi.fn(), ipc: vi.fn(), settings: vi.fn() }));
vi.mock('electron', () => ({ BrowserWindow: { getAllWindows: mocks.windows }, ipcMain: { handle: mocks.ipc } }));
vi.mock('./database-sqlite', () => ({ databaseService: { getSettings: mocks.settings, getThreadById: () => null } }));
vi.mock('./channels/channel-mapping', () => ({ channelMappingService: { getMappingByThreadId: () => null, getAnyMappingByThreadId: () => null } }));
import { getPendingToolApprovals, requestToolApproval, respondToToolApproval, subscribeToolApprovals } from './tool-approval';
import { handleHandoffApprovalRequest } from './handoffApprovalEndpoint';
import { HANDOFF_APPROVAL_PATH } from '../src/lib/handoffApprovals';

let cleanup: (() => void)[] = [];
beforeEach(() => {
    vi.useFakeTimers();
    mocks.windows.mockReturnValue([]);
    mocks.settings.mockReturnValue(null);
});
afterEach(() => {
    for (const request of getPendingToolApprovals()) respondToToolApproval(request.requestId, false);
    cleanup.forEach(fn => fn());
    cleanup = [];
    vi.useRealTimers();
});
const request = () => requestToolApproval({ source: 'bash', title: 'Fixture', message: 'printf fixture', threadId: 'fixture-thread' });
describe('one host approval state across IPC and authenticated handoff', () => {
    it('registers before a synchronous transport response', async () => {
        cleanup.push(
            subscribeToolApprovals(event => {
                if (event.type === 'show') expect(respondToToolApproval(event.request.requestId, true)).toBe(true);
            })
        );
        expect(await request()).toMatchObject({ approved: true, action: 'allow_once' });
        expect(getPendingToolApprovals()).toEqual([]);
    });
    it('retains a pending approval when the handoff disconnects; never auto-allows', async () => {
        const unsubscribe = subscribeToolApprovals(() => {});
        const decision = request();
        const [pending] = getPendingToolApprovals();
        unsubscribe();
        expect(pending.threadId).toBe('fixture-thread');
        expect(getPendingToolApprovals()).toHaveLength(1);
        expect(respondToToolApproval(pending.requestId, { action: 'deny_with_reason', reason: ' no thanks ' })).toBe(true);
        expect(await decision).toMatchObject({ approved: false, denyReason: 'no thanks' });
        expect(respondToToolApproval(pending.requestId, true)).toBe(false);
    });
    it('aborts only the corresponding pending request', async () => {
        cleanup.push(subscribeToolApprovals(() => {}));
        const controller = new AbortController();
        const first = requestToolApproval({ source: 'ptc', title: 'one', message: 'one', abortSignal: controller.signal });
        const second = request();
        controller.abort();
        expect(await first).toMatchObject({ approved: false, reason: 'aborted' });
        expect(getPendingToolApprovals()).toHaveLength(1);
        respondToToolApproval(getPendingToolApprovals()[0].requestId, false);
        expect(await second).toMatchObject({ reason: 'rejected' });
    });
    it('preserves no-window denial and timeout denial', async () => {
        expect(await request()).toMatchObject({ approved: false, reason: 'no-window' });
        cleanup.push(subscribeToolApprovals(() => {}));
        const decision = request();
        await vi.advanceTimersByTimeAsync(600_000);
        expect(await decision).toMatchObject({ approved: false, reason: 'timeout' });
    });
    it('returns defensive snapshots without changing host metadata', async () => {
        cleanup.push(subscribeToolApprovals(() => {}));
        const decision = request();
        getPendingToolApprovals()[0].title = 'changed';
        const response = handleHandoffApprovalRequest(HANDOFF_APPROVAL_PATH, 'GET');
        expect(await response?.json()).toMatchObject([{ title: 'Fixture' }]);
        respondToToolApproval(getPendingToolApprovals()[0].requestId, false);
        await decision;
    });
    it('rejects invalid responses without deciding the pending request', async () => {
        cleanup.push(subscribeToolApprovals(() => {}));
        const decision = request();
        const id = getPendingToolApprovals()[0].requestId;
        for (const body of [
            '{',
            'null',
            JSON.stringify({ requestId: id, response: { action: ['allow_once'] } }),
            JSON.stringify({ requestId: id, response: { action: 'allow_once', reason: 1 } }),
        ]) {
            expect(handleHandoffApprovalRequest(HANDOFF_APPROVAL_PATH, 'POST', Buffer.from(body))?.status).toBe(400);
        }
        expect(getPendingToolApprovals()).toHaveLength(1);
        const body = Buffer.from(JSON.stringify({ requestId: id, response: { action: 'allow_once' } }));
        expect(handleHandoffApprovalRequest(HANDOFF_APPROVAL_PATH, 'POST', body)?.status).toBe(200);
        expect(await decision).toMatchObject({ approved: true });
        expect(handleHandoffApprovalRequest(HANDOFF_APPROVAL_PATH, 'POST', body)?.status).toBe(409);
        expect(handleHandoffApprovalRequest('/api/anything-else', 'GET')).toBeNull();
        expect(handleHandoffApprovalRequest(HANDOFF_APPROVAL_PATH, 'DELETE')?.status).toBe(405);
    });
});
