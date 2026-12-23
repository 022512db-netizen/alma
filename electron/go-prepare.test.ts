import { afterEach, describe, expect, it, vi } from 'vitest';
import { compareGoFinishState, compareGoHead, compareGoStepState, firstDifference, goFinishStateFromWire, goProviderShape } from './go-prepare';

describe('compareGoHead (G7a)', () => {
    afterEach(() => vi.restoreAllMocks());
    const node = { systemPrompt: 'BASE+GUIDE\n\nREFS', dynamicContext: 'DYN', once: ['CARDS'] };

    it('nothing asked of Go: no line', () => {
        const log = vi.spyOn(console, 'log').mockImplementation(() => {});
        expect(compareGoHead('t', undefined, node)).toBeNull();
        expect(log).not.toHaveBeenCalled();
    });

    it('agrees', () => {
        const log = vi.spyOn(console, 'log').mockImplementation(() => {});
        expect(compareGoHead('t', { result: { ...node } }, node)).toBe('agrees');
        expect(log.mock.calls[0][0]).toBe('[GoPrepare] thread t: head agrees with Go (16 chars)');
    });

    it('a Go fallback compares nothing', () => {
        const log = vi.spyOn(console, 'log').mockImplementation(() => {});
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        expect(compareGoHead('t', { fallback: 'skills' }, node)).toBe('skills');
        expect(log.mock.calls[0][0]).toBe('[GoPrepare] thread t: head not composed in Go (skills)');
        expect(warn).not.toHaveBeenCalled();
    });

    it('a mismatch names the side and the offset', () => {
        vi.spyOn(console, 'log').mockImplementation(() => {});
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        expect(compareGoHead('t', { result: { systemPrompt: 'BASE+GUIDE', dynamicContext: 'DYN!', once: [] } }, node)).toBe('mismatch');
        expect(warn.mock.calls.map((c) => String(c[0]).split(':')[0])).toEqual([
            '[GoPrepare] mismatch system prompt, thread t',
            '[GoPrepare] mismatch dynamic context, thread t',
            '[GoPrepare] mismatch once blocks, thread t',
        ]);
        expect(String(warn.mock.calls[0][0])).toContain('at 10 (go 10, node 16)');
    });

    it('firstDifference', () => {
        expect(firstDifference('abc', 'abd')).toBe('at 2 (go 3, node 3): go "abc" node "abd"');
    });
});

describe('finish state (G7 step 5)', () => {
    afterEach(() => vi.restoreAllMocks());
    const wire = {
        providerId: 'p',
        modelId: 'm',
        systemPrompt: 'sys',
        turnStartedAtMs: 1.5,
        generationRequestedAt: 1000.25,
        autoCompactSettings: { enabled: true },
        uiMessageIds: ['u1'],
        effectiveToolKeys: [],
        effectiveSkillIds: ['s'],
        usedMemories: [{ id: 'm1', content: 'c' }],
    };
    const node = {
        providerId: 'p',
        modelId: 'm',
        systemPrompt: 'sys',
        turnStartedAtMs: 1.5,
        generationRequestedAt: 0.25,
        autoCompactSettings: { enabled: true },
        uiMessagesForCompaction: [{ id: 'u1' }],
        effectiveSkillIds: ['s'],
        usedMemories: [{ id: 'm1', content: 'c', score: 1 }],
    };

    it('reads the wire (null lists and settings are empty / absent)', () => {
        expect(goFinishStateFromWire(null)).toBeNull();
        expect(goFinishStateFromWire({ ...wire, modelId: 1 })).toBeNull();
        expect(goFinishStateFromWire({ ...wire, usedMemories: [{ id: 'x' }] })).toBeNull();
        const r = goFinishStateFromWire({ ...wire, autoCompactSettings: null, uiMessageIds: null, usedMemories: null });
        expect(r).toMatchObject({ autoCompactSettings: undefined, uiMessageIds: null, usedMemories: [] });
        expect(goFinishStateFromWire({ ...wire, uiMessageIds: undefined })).toMatchObject({ uiMessageIds: [] });
        expect(goFinishStateFromWire({ ...wire, uiMessageIds: [1] })).toBeNull();
    });

    it('agrees field by field; Node keeps its clock and objects', () => {
        const log = vi.spyOn(console, 'log').mockImplementation(() => {});
        const { agree, mismatch } = compareGoFinishState('t', goFinishStateFromWire(wire)!, node, 1000);
        expect(mismatch).toEqual([]);
        expect(log).toHaveBeenCalledWith('[GoPrepare] thread t: finish state agrees with Go');
        expect(agree.generationRequestedAt).toBe(0.25);
        expect(agree.usedMemories).toBe(node.usedMemories);
        expect(agree.uiMessagesForCompaction).toBe(node.uiMessagesForCompaction);
        expect(agree.effectiveToolKeys).toBeUndefined();
        expect(agree.systemPrompt).toBe('sys');
    });

    it('reads an undefined summaryModel as the null the wire carries', () => {
        const settings = { enabled: true, threshold: 80, keepRecentMessages: 4 };
        const go = goFinishStateFromWire({ ...wire, autoCompactSettings: { ...settings, summaryModel: null } })!;
        const same = compareGoFinishState('t', go, { ...node, autoCompactSettings: { ...settings, summaryModel: undefined } }, 1000);
        expect(same.mismatch).not.toContain('autoCompactSettings');
        const other = compareGoFinishState('t', go, { ...node, autoCompactSettings: { ...settings, summaryModel: 'p:m' } }, 1000);
        expect(other.mismatch).toContain('autoCompactSettings');
    });

    it("adopts Go's own stream clock (goClock) on Node's performance clock", () => {
        vi.spyOn(console, 'log').mockImplementation(() => {});
        expect(goFinishStateFromWire({ ...wire, goClock: 'yes' })).toBeNull();
        const go = goFinishStateFromWire({ ...wire, generationRequestedAt: 1250.5, goClock: true })!;
        expect(go.goClock).toBe(true);
        const { agree, mismatch } = compareGoFinishState('t', go, node, 1000);
        expect(mismatch).toEqual([]);
        expect(agree.generationRequestedAt).toBe(250.5);
    });

    it('leaves the ui messages to Node when Go cannot tell', () => {
        vi.spyOn(console, 'log').mockImplementation(() => {});
        const { agree, mismatch } = compareGoFinishState('t', { ...goFinishStateFromWire(wire)!, uiMessageIds: null }, { ...node, uiMessagesForCompaction: [{ id: 'u1' }, { id: 's1' }] }, 1000);
        expect(mismatch).toEqual([]);
        expect(agree).not.toHaveProperty('uiMessagesForCompaction');
    });

    it('logs and leaves out what differs', () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const go = goFinishStateFromWire({ ...wire, systemPrompt: 'sysX', effectiveToolKeys: ['Bash'] })!;
        const { agree, mismatch } = compareGoFinishState('t', go, node, 999);
        expect(mismatch).toEqual(['systemPrompt', 'generationRequestedAt', 'effectiveToolKeys']);
        expect(agree).not.toHaveProperty('systemPrompt');
        expect(agree).not.toHaveProperty('generationRequestedAt');
        expect(agree.modelId).toBe('m');
        expect(warn.mock.calls[0][0]).toMatch(/^\[GoPrepare\] mismatch finish state systemPrompt, thread t: at 3/);
    });

    // Group 2: the run context and the provider.
    const ctxWire = {
        ...wire,
        provider: { id: 'p', type: 'openai', baseURL: 'http://x', enabled: true, hasCustomHeaders: true },
        turnVisionInput: true,
        toolCatalog: ['Bash', 'Read'],
        skillAllow: ['s'],
    };
    const tools = { Bash: { execute() {} }, Read: { execute() {} } };
    const ctxNode = {
        ...node,
        provider: { id: 'p', type: 'openai', name: '', baseURL: 'http://x', apiKey: 'secret', enabled: true, customHeaders: '{"a":"b"}' },
        turnVisionInput: true,
        selectedTools: tools,
        skillAllow: ['s'],
    };

    it('reads group 2 off the wire (absent: not sent; bad: unreadable)', () => {
        expect(goFinishStateFromWire(wire)).not.toHaveProperty('provider');
        expect(goFinishStateFromWire(wire)).not.toHaveProperty('skillAllow');
        expect(goFinishStateFromWire({ ...ctxWire, provider: null, turnVisionInput: null, skillAllow: null })).toMatchObject({ provider: null, turnVisionInput: null, skillAllow: null });
        expect(goFinishStateFromWire({ ...ctxWire, toolCatalog: [1] })).toBeNull();
        expect(goFinishStateFromWire({ ...ctxWire, skillAllow: 's' })).toBeNull();
        expect(goFinishStateFromWire({ ...ctxWire, provider: [] })).toBeNull();
        expect(goFinishStateFromWire({ ...ctxWire, turnVisionInput: 1 })).toBeNull();
    });

    it('compares the provider as Go reads it, keeping Node objects', () => {
        expect(goProviderShape(ctxNode.provider)).toEqual(ctxWire.provider);
        expect(goProviderShape(null)).toBeNull();
        const log = vi.spyOn(console, 'log').mockImplementation(() => {});
        const { agree, mismatch } = compareGoFinishState('t', goFinishStateFromWire(ctxWire)!, ctxNode, 1000, 'finalize state');
        expect(mismatch).toEqual([]);
        expect(log).toHaveBeenCalledWith('[GoPrepare] thread t: finalize state agrees with Go');
        expect(agree.provider).toBe(ctxNode.provider);
        expect(agree.selectedTools).toBe(tools);
        expect(agree.turnVisionInput).toBe(true);
        expect(agree.skillAllow).toEqual(['s']);
        const none = compareGoFinishState('t', goFinishStateFromWire({ ...ctxWire, provider: null, turnVisionInput: null, toolCatalog: [], skillAllow: null })!, { ...node }, 1000);
        expect(none.mismatch).toEqual([]);
        expect(none.agree).toHaveProperty('turnVisionInput', undefined);
    });

    it('logs each group 2 field that differs', () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const go = goFinishStateFromWire({ ...ctxWire, provider: { ...ctxWire.provider, enabled: false }, turnVisionInput: false, toolCatalog: ['Bash'], skillAllow: null })!;
        const { agree, mismatch } = compareGoFinishState('t', go, ctxNode, 1000);
        expect(mismatch).toEqual(['provider', 'turnVisionInput', 'selectedTools', 'skillAllow']);
        expect(agree).not.toHaveProperty('selectedTools');
        expect(warn.mock.calls.map(c => c[0])).toContain('[GoPrepare] mismatch finish state skillAllow, thread t: go null, node ["s"]');
    });
});

describe('compareGoStepState (G7 step 5, group 3)', () => {
    afterEach(() => vi.restoreAllMocks());

    it('compares the model and, when sent, the binding hash', () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const hash = vi.fn(() => 'h');
        expect(compareGoStepState('t', { modelId: 'm' }, { modelId: 'm', systemHash: hash })).toBe(true);
        expect(hash).not.toHaveBeenCalled();
        expect(compareGoStepState('t', { modelId: 'm', systemHash: 'h' }, { modelId: 'm', systemHash: hash })).toBe(true);
        expect(compareGoStepState('t', { modelId: 'x', systemHash: 'g' }, { modelId: 'm', systemHash: hash })).toBe(false);
        expect(warn.mock.calls.map(c => c[0])).toEqual(['[GoPrepare] mismatch step state modelId, thread t: go "x", node "m"', '[GoPrepare] mismatch step state systemHash, thread t']);
        expect(compareGoStepState('t', null, { modelId: 'm', systemHash: hash })).toBe(false);
    });
});
