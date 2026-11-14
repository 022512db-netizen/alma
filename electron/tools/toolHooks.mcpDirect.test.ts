import { afterEach, describe, expect, it } from 'vitest';
import { pluginHooks } from '../plugins/hooks';
import { setPersonalAgent } from '../personal/personalAgent';
import { mcpDirectAllowed, toolTimeoutSettings } from './toolHooks';

// go-bridge(turns) B7: a Go turn calls MCP servers directly only when
// wrapToolExecute would add nothing it does not reproduce.
describe('mcpDirectAllowed', () => {
    afterEach(() => {
        pluginHooks.unregisterPlugin('ct-b7');
        setPersonalAgent(null);
    });

    it('allows a plain turn', () => {
        expect(mcpDirectAllowed({ threadId: 't1', source: 'desktop' })).toBe(true);
    });

    it('refuses while any plugin hooks tool execution', () => {
        for (const hook of ['tool.willExecute', 'tool.didExecute', 'tool.onError'] as const) {
            const d = pluginHooks.register('ct-b7', hook, (async () => {}) as any);
            expect(mcpDirectAllowed({ threadId: 't1' })).toBe(false);
            d.dispose();
            expect(mcpDirectAllowed({ threadId: 't1' })).toBe(true);
        }
    });

    it("refuses the personal agent's main thread and its background turns", () => {
        setPersonalAgent({
            mainThreadId: () => 'main',
            isBackgroundTurn: (threadId: string | undefined, source: string | undefined) => threadId === 'bg' && source === 'personal',
        } as any);
        expect(mcpDirectAllowed({ threadId: 'main' })).toBe(false);
        expect(mcpDirectAllowed({ threadId: 'bg', source: 'personal' })).toBe(false);
        expect(mcpDirectAllowed({ threadId: 'other', source: 'desktop' })).toBe(true);
    });

    it('reports the timeouts resolveToolTimeoutMs reads', () => {
        expect(toolTimeoutSettings()).toEqual({ timeoutMs: 300_000, longTimeoutMs: 14_400_000, maxTimeoutMs: 1_800_000 });
    });
});
