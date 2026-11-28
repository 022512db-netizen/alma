import { afterEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    analyze: vi.fn(),
    approval: vi.fn(),
    withoutAsking: vi.fn(),
    highRiskOnly: vi.fn(() => false),
    local: vi.fn((_command: string): unknown => null),
}));
vi.mock('./bash-analyzer', () => ({
    analyzeBashCommand: mocks.analyze,
    askOnlyForHighRisk: () => mocks.highRiskOnly(),
    quickLocalAnalysis: (command: string) => mocks.local(command),
    // The real rule, kept in step with bash-analyzer.ts (that module needs the database).
    skipsCardForRisk: (a: { byModel?: boolean; riskLevel: string }, on: boolean) => on && a.byModel === true && a.riskLevel !== 'high',
}));
vi.mock('../tool-approval', () => ({ requestToolApproval: mocks.approval, decideWithoutAsking: async (input: unknown) => mocks.withoutAsking(input) }));

import { bashApprovalGate } from './bash';

afterEach(() => {
    vi.clearAllMocks();
    mocks.highRiskOnly.mockReturnValue(false);
    mocks.local.mockReturnValue(null);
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

    it('tells the card why it asks: the model, a local rule, or no check', async () => {
        mocks.withoutAsking.mockReturnValue(null);
        mocks.approval.mockResolvedValue({ requestId: 'r', approved: true, reason: 'approved', action: 'allow_once' });
        mocks.analyze.mockResolvedValueOnce({ needsPermission: true, description: 'Renders the video', riskLevel: 'medium', mightModifyFiles: true, byModel: true });
        await bashApprovalGate('ffmpeg -i a.mov b.mp4', '/work', 'call-5');
        mocks.local.mockReturnValueOnce({ needsPermission: true, description: 'Execute: rm -rf x', riskLevel: 'medium', mightModifyFiles: true });
        mocks.analyze.mockResolvedValueOnce({ needsPermission: true, description: 'Execute: rm -rf x', riskLevel: 'medium', mightModifyFiles: true });
        await bashApprovalGate('rm -rf x', '/work', 'call-6');
        mocks.analyze.mockResolvedValueOnce({ needsPermission: true, description: 'Execute command: ffmpeg -i a.mov b.mp4', riskLevel: 'medium', mightModifyFiles: false });
        await bashApprovalGate('ffmpeg -i a.mov b.mp4', '/work', 'call-7');
        expect(mocks.approval.mock.calls.map(([input]) => input.metadata)).toMatchObject([
            { description: 'Renders the video', mightModifyFiles: true, basis: 'model' },
            { description: 'Execute: rm -rf x', basis: 'rule' },
            { basis: 'unchecked', mightModifyFiles: false },
        ]);
    });
});
