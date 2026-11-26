import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
const mocks = vi.hoisted(() => ({ windows: vi.fn(), ipc: vi.fn(), settings: vi.fn() }));
vi.mock('./headless/electron-shim', () => ({ BrowserWindow: { getAllWindows: mocks.windows }, ipcMain: { handle: mocks.ipc } }));
vi.mock('./database-sqlite', () => ({ databaseService: { getSettings: mocks.settings, getThreadById: () => null } }));
vi.mock('./channels/channel-mapping', () => ({ channelMappingService: { getMappingByThreadId: () => null, getAnyMappingByThreadId: () => null } }));
import { approvalWithoutAsking, getPendingToolApprovals, requestToolApproval, respondToToolApproval, subscribeToolApprovals } from './tool-approval';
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

describe('approvalWithoutAsking', () => {
    const input = { source: 'bash' as const, title: '', message: '', threadId: 'fixture-thread', metadata: { command: 'make test' } };
    afterEach(() => {
        vi.unstubAllEnvs();
    });
    it('is null when someone would be asked', () => {
        expect(approvalWithoutAsking(input)).toBeNull();
    });
    it('follows the headless policy', () => {
        vi.stubEnv('ALMA_HEADLESS', '1');
        vi.stubEnv('ALMA_TOOL_APPROVAL', 'auto');
        expect(approvalWithoutAsking(input)).toMatchObject({ approved: true });
        vi.stubEnv('ALMA_TOOL_APPROVAL', 'deny');
        expect(approvalWithoutAsking(input)).toMatchObject({ approved: false });
        vi.stubEnv('ALMA_TOOL_APPROVAL', 'ask');
        expect(approvalWithoutAsking(input)).toBeNull();
    });
    it('approves under global auto-approve and for subagent or channel runs', () => {
        expect(approvalWithoutAsking({ ...input, metadata: { ...input.metadata, isSubagent: true } })).toMatchObject({ approved: true });
        expect(approvalWithoutAsking({ ...input, metadata: { ...input.metadata, source: 'discord' } })).toMatchObject({ approved: true });
        mocks.settings.mockReturnValue({ settingsData: JSON.stringify({ security: { autoApproveToolRequests: true } }) });
        expect(approvalWithoutAsking(input)).toMatchObject({ approved: true, action: 'allow_once' });
    });
});

describe('Always Allow on one of several waiting cards', () => {
    const ptc = (threadId: string, toolCallId: string) =>
        requestToolApproval({ source: 'ptc', title: 'Allow run_script (programmatic tool calling)?', message: 'code', threadId, metadata: { toolCallId } });
    it('settles the parallel siblings it covers, not just the card it was pressed on', async () => {
        cleanup.push(subscribeToolApprovals(() => {}));
        const first = ptc('parallel-thread', 'call_a');
        const second = ptc('parallel-thread', 'call_b');
        const elsewhere = ptc('other-thread', 'call_c');
        expect(getPendingToolApprovals()).toHaveLength(3);
        const [pendingFirst] = getPendingToolApprovals();
        expect(respondToToolApproval(pendingFirst.requestId, { action: 'allow_always' })).toBe(true);
        expect(await first).toMatchObject({ approved: true, action: 'allow_always' });
        expect(await second).toMatchObject({ approved: true, action: 'allow_always' });
        // Another thread's grant is its own: that card still waits.
        expect(getPendingToolApprovals().map(r => r.metadata?.toolCallId)).toEqual(['call_c']);
        respondToToolApproval(getPendingToolApprovals()[0].requestId, false);
        expect(await elsewhere).toMatchObject({ approved: false });
    });
    it('Allow once leaves the sibling asking', async () => {
        cleanup.push(subscribeToolApprovals(() => {}));
        const first = ptc('once-thread', 'call_a');
        const second = ptc('once-thread', 'call_b');
        respondToToolApproval(getPendingToolApprovals()[0].requestId, { action: 'allow_once' });
        expect(await first).toMatchObject({ approved: true, action: 'allow_once' });
        expect(getPendingToolApprovals()).toHaveLength(1);
        respondToToolApproval(getPendingToolApprovals()[0].requestId, false);
        expect(await second).toMatchObject({ approved: false });
    });
});
