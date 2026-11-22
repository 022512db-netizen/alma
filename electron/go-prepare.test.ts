import { afterEach, describe, expect, it, vi } from 'vitest';
import { compareGoFinishState, compareGoHead, firstDifference, goFinishStateFromWire } from './go-prepare';

describe('compareGoHead (G7a)', () => {
    afterEach(() => vi.restoreAllMocks());
    const node = { systemPrompt: 'BASE+GUIDE\n\nREFS', dynamicContext: 'DYN' };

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
        expect(compareGoHead('t', { result: { systemPrompt: 'BASE+GUIDE', dynamicContext: 'DYN!' } }, node)).toBe('mismatch');
        expect(warn.mock.calls.map((c) => String(c[0]).split(':')[0])).toEqual([
            '[GoPrepare] mismatch system prompt, thread t',
            '[GoPrepare] mismatch dynamic context, thread t',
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
});
