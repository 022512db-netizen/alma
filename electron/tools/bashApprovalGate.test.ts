import { afterEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    analyze: vi.fn(),
    approval: vi.fn(),
    withoutAsking: vi.fn(),
    highRiskOnly: vi.fn(() => false),
}));
vi.mock('./bash-analyzer', () => ({
    analyzeBashCommand: mocks.analyze,
    askOnlyForHighRisk: () => mocks.highRiskOnly(),
    // The real rule, kept in step with bash-analyzer.ts (that module needs the database).
    skipsCardForRisk: (a: { byModel?: boolean; riskLevel: string }, on: boolean) => on && a.byModel === true && a.riskLevel !== 'high',
}));
vi.mock('../tool-approval', () => ({ requestToolApproval: mocks.approval, decideWithoutAsking: async (input: unknown) => mocks.withoutAsking(input) }));

import { bashApprovalGate } from './bash';

afterEach(() => {
    vi.clearAllMocks();
    mocks.highRiskOnly.mockReturnValue(false);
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

    it('asking only for high risk runs a command the tool model rated medium without a card', async () => {
        mocks.withoutAsking.mockReturnValue(null);
        mocks.highRiskOnly.mockReturnValue(true);
        mocks.analyze.mockResolvedValue({ needsPermission: true, description: 'installs deps', riskLevel: 'medium', mightModifyFiles: true, byModel: true });
        await bashApprovalGate('pnpm install', '/work', 'call-3');
        expect(mocks.approval).not.toHaveBeenCalled();
    });

    it('asking only for high risk still asks for a high-risk command, a local danger rule and the no-model fallback', async () => {
        mocks.withoutAsking.mockReturnValue(null);
        mocks.highRiskOnly.mockReturnValue(true);
        mocks.approval.mockResolvedValue({ requestId: 'r', approved: true, reason: 'approved', action: 'allow_once' });
        for (const analysis of [
            { needsPermission: true, description: 'pushes', riskLevel: 'high', mightModifyFiles: false, byModel: true },
            { needsPermission: true, description: 'Execute: rm -rf x', riskLevel: 'medium', mightModifyFiles: true },
        ]) {
            mocks.analyze.mockResolvedValueOnce(analysis);
            await bashApprovalGate('cmd', '/work', 'call-4');
        }
        expect(mocks.approval).toHaveBeenCalledTimes(2);
    });
});
