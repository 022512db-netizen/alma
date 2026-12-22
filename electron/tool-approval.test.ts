import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
const mocks = vi.hoisted(() => ({ windows: vi.fn(), ipc: vi.fn(), settings: vi.fn(), grants: new Map<string, string>(), threads: new Map<string, { workspaceId: string | null }>(), workspaces: new Map<string, { parentWorkspaceId: string | null }>() }));
vi.mock('./headless/electron-shim', () => ({ BrowserWindow: { getAllWindows: mocks.windows }, ipcMain: { handle: mocks.ipc } }));
vi.mock('./database-sqlite', () => ({
    databaseService: {
        getSettings: mocks.settings,
        getThreadById: (id: string) => mocks.threads.get(id) ?? null,
        getWorkspaceById: (id: string) => mocks.workspaces.get(id),
        addToolApprovalGrants: (threadId: string, keys: string[]) => keys.forEach(key => mocks.grants.set(key, threadId)),
        hasToolApprovalGrant: (keys: string[]) => keys.some(key => mocks.grants.has(key)),
    },
}));
vi.mock('./channels/channel-mapping', () => ({ channelMappingService: { getMappingByThreadId: () => null, getAnyMappingByThreadId: () => null } }));
import { approvalWithoutAsking, approveWaitingRequests, autoApproveOn, getPendingToolApprovals, isDestructiveBashCommand, requestToolApproval, respondToToolApproval, subscribeToolApprovals } from './tool-approval';
import { handleHandoffApprovalRequest } from './handoffApprovalEndpoint';
import { HANDOFF_APPROVAL_PATH } from '../shared/lib/handoffApprovals';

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
        // An unanswered card waits a day for its user, not 10 minutes.
        await vi.advanceTimersByTimeAsync(12 * 3_600_000);
        expect(getPendingToolApprovals()).toHaveLength(1);
        await vi.advanceTimersByTimeAsync(12 * 3_600_000);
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
        expect(approvalWithoutAsking({ ...input, metadata: { ...input.metadata, source: 'weixin' } })).toMatchObject({ approved: true });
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

describe('Always Allow outlives the server', () => {
    it('keeps a thread grant in the database and honors one found there', async () => {
        cleanup.push(subscribeToolApprovals(() => {}));
        const bash = (threadId: string, command: string) =>
            requestToolApproval({ source: 'bash', title: 'Allow Bash Command?', message: command, threadId, metadata: { command } });
        const first = bash('durable-thread', 'ffmpeg -i a.mov b.mp4');
        respondToToolApproval(getPendingToolApprovals()[0].requestId, { action: 'allow_always' });
        expect(await first).toMatchObject({ approved: true, action: 'allow_always' });
        expect(mocks.grants.get('bash:thread:durable-thread:all')).toBe('durable-thread');

        // As after a restart: the grant is only in the database.
        mocks.grants.set('bash:thread:restarted-thread:all', 'restarted-thread');
        expect(await bash('restarted-thread', 'ffmpeg -i b.mp4 c.gif')).toMatchObject({ approved: true, action: 'allow_always' });
        expect(getPendingToolApprovals()).toEqual([]);
        // Another thread still asks.
        const elsewhere = bash('fresh-thread', 'ls');
        expect(getPendingToolApprovals()).toHaveLength(1);
        respondToToolApproval(getPendingToolApprovals()[0].requestId, false);
        expect(await elsewhere).toMatchObject({ approved: false });
    });
    it('keeps a threadless grant in memory only', async () => {
        cleanup.push(subscribeToolApprovals(() => {}));
        const size = mocks.grants.size;
        const decision = requestToolApproval({ source: 'acp', title: 'x', message: 'y', metadata: { toolName: 'edit' } });
        respondToToolApproval(getPendingToolApprovals()[0].requestId, { action: 'allow_always' });
        expect(await decision).toMatchObject({ approved: true });
        expect(mocks.grants.size).toBe(size);
    });
});

describe('a destructive command is never under the thread grant (Discord: flydreamu2)', () => {
    const bash = (threadId: string, command: string) =>
        requestToolApproval({ source: 'bash', title: 'Allow Bash Command?', message: command, threadId, metadata: { command } });
    it('asks after the thread was allowed, and its own Always Allow covers that command only', async () => {
        cleanup.push(subscribeToolApprovals(() => {}));
        const first = bash('wipe-thread', 'ls -la 2>&1');
        respondToToolApproval(getPendingToolApprovals()[0].requestId, { action: 'allow_always' });
        expect(await first).toMatchObject({ approved: true, action: 'allow_always' });
        expect(await bash('wipe-thread', 'git status')).toMatchObject({ approved: true, action: 'allow_always' });

        const wipe = bash('wipe-thread', 'cd x && rm -rf "$base"');
        expect(getPendingToolApprovals()).toHaveLength(1);
        respondToToolApproval(getPendingToolApprovals()[0].requestId, { action: 'allow_always' });
        expect(await wipe).toMatchObject({ approved: true });
        expect(mocks.grants.has('bash:thread:wipe-thread:command:cd x && rm -rf "$base"')).toBe(true);
        expect(await bash('wipe-thread', 'cd x && rm -rf "$base"')).toMatchObject({ approved: true, action: 'allow_always' });

        const reset = bash('wipe-thread', 'git reset --hard HEAD~3');
        expect(getPendingToolApprovals()).toHaveLength(1);
        respondToToolApproval(getPendingToolApprovals()[0].requestId, false);
        expect(await reset).toMatchObject({ approved: false });
    });
    it.each([
        ['rm -rf build', true],
        ['find . -name "*.o" -delete', true],
        ['git push --force origin main', true],
        ['git clean -fdx', true],
        ['sudo ls', true],
        ['dd if=a.img of=/dev/disk2', true],
        ['rm a.txt', false],
        ['git push origin main', false],
        ['npm run perform -r', false],
    ])('%s destructive: %s', (command, want) => {
        expect(isDestructiveBashCommand(command)).toBe(want);
    });
});

describe('trusted projects (X: @fukui_wuzhi)', () => {
    const ask = (threadId: string) => approvalWithoutAsking({ source: 'bash', title: 'Bash', message: 'rm -rf build', threadId, metadata: { command: 'rm -rf build' } });
    const trust = (ids: unknown) => mocks.settings.mockReturnValue({ settingsData: JSON.stringify({ security: { trustedWorkspaceIds: ids } }) });
    beforeEach(() => {
        mocks.threads.set('in-project', { workspaceId: 'ws-proj' });
        mocks.threads.set('in-worktree', { workspaceId: 'ws-wt' });
        mocks.threads.set('elsewhere', { workspaceId: 'ws-other' });
        mocks.threads.set('no-project', { workspaceId: null });
        mocks.workspaces.set('ws-proj', { parentWorkspaceId: null });
        mocks.workspaces.set('ws-wt', { parentWorkspaceId: 'ws-proj' });
        mocks.workspaces.set('ws-other', { parentWorkspaceId: null });
    });
    afterEach(() => {
        mocks.threads.clear();
        mocks.workspaces.clear();
    });
    it('runs a trusted project and its worktrees without asking', () => {
        trust(['ws-proj']);
        expect(ask('in-project')).toMatchObject({ approved: true, action: 'allow_once' });
        expect(ask('in-worktree')).toMatchObject({ approved: true, action: 'allow_once' });
    });
    it('still asks in other projects, chats without one, and with nothing trusted', () => {
        trust(['ws-proj']);
        expect(ask('elsewhere')).toBeNull();
        expect(ask('no-project')).toBeNull();
        trust([]);
        expect(ask('in-project')).toBeNull();
        trust('ws-proj');
        expect(ask('in-project')).toBeNull();
    });
});

describe('auto-approve turned on while cards wait (Discord: Miracle-)', () => {
    it('approves the cards already waiting, not just the requests after it', async () => {
        cleanup.push(subscribeToolApprovals(() => {}));
        const script = requestToolApproval({ source: 'ptc', title: 'run_script', message: 'x', threadId: 'fixture-thread' });
        const bash = request();
        expect(getPendingToolApprovals()).toHaveLength(2);
        expect(approveWaitingRequests()).toBe(2);
        expect(await script).toMatchObject({ approved: true, action: 'allow_once' });
        expect(await bash).toMatchObject({ approved: true, action: 'allow_once' });
        expect(getPendingToolApprovals()).toEqual([]);
        expect(autoApproveOn({ security: { autoApproveToolRequests: true } })).toBe(true);
        expect(autoApproveOn({ security: { autoApproveToolRequests: 'true' } })).toBe(false);
        expect(autoApproveOn(null)).toBe(false);
    });
});
