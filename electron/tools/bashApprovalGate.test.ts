import { afterEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    analyze: vi.fn(),
    approval: vi.fn(),
    withoutAsking: vi.fn(),
}));
vi.mock('./bash-analyzer', () => ({ analyzeBashCommand: mocks.analyze }));
vi.mock('../tool-approval', () => ({ requestToolApproval: mocks.approval, decideWithoutAsking: async (input: unknown) => mocks.withoutAsking(input) }));

import { bashApprovalGate } from './bash';

afterEach(() => {
    vi.clearAllMocks();
});

describe('bashApprovalGate', () => {
    it('skips the analyzer model call when the command is approved without asking', async () => {
        mocks.withoutAsking.mockReturnValue({ requestId: 'r', approved: true, reason: 'approved', action: 'allow_once' });
        await bashApprovalGate('python3 build.py > out.txt', '/work', 'call-1');
        expect(mocks.analyze).not.toHaveBeenCalled();
        expect(mocks.approval).not.toHaveBeenCalled();
        expect(mocks.withoutAsking.mock.calls[0][0]).toMatchObject({ source: 'bash', metadata: { command: 'python3 build.py > out.txt' } });
    });

    it('still analyzes and asks when someone would be asked', async () => {
        mocks.withoutAsking.mockReturnValue(null);
        mocks.analyze.mockResolvedValue({ needsPermission: true, description: 'writes a file', riskLevel: 'low', mightModifyFiles: true });
        mocks.approval.mockResolvedValue({ requestId: 'r', approved: true, reason: 'approved', action: 'allow_once' });
        await bashApprovalGate('python3 build.py > out.txt', '/work', 'call-1');
        expect(mocks.analyze).toHaveBeenCalledOnce();
        expect(mocks.approval.mock.calls[0][0]).toMatchObject({ metadata: { command: 'python3 build.py > out.txt', riskLevel: 'low', toolCallId: 'call-1' } });
    });

    it('a headless deny still goes through the analyzer, so read-only commands keep running', async () => {
        mocks.withoutAsking.mockReturnValue({ requestId: 'r', approved: false, reason: 'rejected', action: 'deny' });
        mocks.analyze.mockResolvedValue({ needsPermission: false, description: 'lists files', riskLevel: 'safe', mightModifyFiles: false });
        await bashApprovalGate('ls', '/work', 'call-2');
        expect(mocks.analyze).toHaveBeenCalledOnce();
        expect(mocks.approval).not.toHaveBeenCalled();
    });
});
