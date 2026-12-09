import { afterEach, describe, expect, it } from 'vitest';
import { pluginHooks } from '../plugins/hooks';
import { setPersonalAgent } from '../personal/personalAgent';
import {
    clearPersonalGated,
    goTurnPersonalGate,
    goTurnToolsAllowed,
    markPersonalGated,
    toolHooksContext,
    wrapToolsWithHooks,
} from './toolHooks';

// G178: with the personal agent Go's, a Go turn acks and gates its own tool
// calls; Node skips both for a call Go says it gated.
function fakeAgent(gatesInGoTurns: boolean, block: string | null = null) {
    const seen = { gates: [] as string[], notes: 0 };
    setPersonalAgent({
        gatesInGoTurns,
        mainThreadId: () => 'main',
        isBackgroundTurn: () => false,
        noteToolCall: () => {
            seen.notes++;
        },
        gate: async (tool: string) => {
            seen.gates.push(tool);
            return block;
        },
    } as any);
    return seen;
}

describe('personal gate on Go turns', () => {
    afterEach(() => {
        pluginHooks.unregisterPlugin('ct-g178');
        setPersonalAgent(null);
    });

    it("runs the main thread's tools in Go when Go gates them", () => {
        fakeAgent(false);
        expect(goTurnToolsAllowed({ threadId: 'main' })).toBe(false);
        expect(goTurnPersonalGate('cron')).toBeNull();
        fakeAgent(true);
        expect(goTurnToolsAllowed({ threadId: 'main' })).toBe(true);
        expect(goTurnPersonalGate('cron')).toEqual({ source: 'cron' });
        expect(goTurnPersonalGate(undefined)).toEqual({});
    });

    it('keeps the tools in Node while a plugin hooks tool execution', () => {
        fakeAgent(true);
        const d = pluginHooks.register('ct-g178', 'tool.willExecute', (async () => {}) as any);
        expect(goTurnToolsAllowed({ threadId: 'main' })).toBe(false);
        expect(goTurnToolsAllowed({ threadId: 'other' })).toBe(false);
        expect(goTurnPersonalGate('cron')).toBeNull();
        d.dispose();
    });

    it('skips the ack and gate once for a call Go gated', async () => {
        const seen = fakeAgent(true, 'blocked by rules');
        const tools = wrapToolsWithHooks({ Lookup: { execute: async () => 'ran' } }) as {
            Lookup: { execute: (input: unknown, opts: unknown) => Promise<unknown> };
        };
        const run = (id: string) =>
            toolHooksContext.runWithContext({ threadId: 'main', messageId: 'm' }, () => tools.Lookup.execute({}, { toolCallId: id }));

        markPersonalGated('c1');
        expect(await run('c1')).toBe('ran');
        expect(seen).toEqual({ gates: [], notes: 0 });
        // Once: a call inside it that reuses the id is gated here.
        expect(await run('c1')).toBe('blocked by rules');
        expect(seen.gates).toEqual(['Lookup']);
        expect(seen.notes).toBe(1);

        markPersonalGated('c2');
        clearPersonalGated('c2');
        expect(await run('c2')).toBe('blocked by rules');
    });
});
