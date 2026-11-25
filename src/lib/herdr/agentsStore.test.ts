// A new agent tab whose shell is slow to reach its prompt still gets its agent.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AgentsStore } from './agentsStore';
import type { HerdrBackend } from './backend';
import type { HerdrWorkspace } from './models';

function storeAnswering(answer: (method: string, calls: number) => unknown) {
    const calls: { method: string; params: Record<string, unknown> }[] = [];
    const backend = {
        post: async (_path: string, body: { method: string; params: Record<string, unknown> }) => {
            calls.push(body);
            const result = answer(body.method, calls.filter(c => c.method === body.method).length);
            if (result instanceof Error) return { ok: true, status: 200, json: { error: { message: result.message } } };
            return { ok: true, status: 200, json: { result } };
        },
    } as unknown as HerdrBackend;
    return { store: new AgentsStore(backend), calls };
}

const workspace = { id: 'w1' } as HerdrWorkspace;
const methods = (calls: { method: string }[]) => calls.map(c => c.method);

describe('newAgentTab', () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it('asks again while the shell is still reading its rc files', async () => {
        const { store, calls } = storeAnswering((method, n) => {
            if (method === 'tab.create') return { pane_id: 'p1' };
            if (method === 'agent.start') return n < 4 ? new Error('pane p1 is not an available shell') : { agent: {} };
            return null;
        });
        const opened = store.newAgentTab(workspace, '/repo');
        await vi.runAllTimersAsync();
        expect(await opened).toBe('p1');
        expect(methods(calls).filter(m => m === 'agent.start')).toHaveLength(4);
        expect(methods(calls)).not.toContain('pane.send_text');
        const names = calls.filter(c => c.method === 'agent.start').map(c => c.params.name);
        expect(new Set(names).size).toBe(1);
    });

    it('types the command when the shell never settles', async () => {
        const { store, calls } = storeAnswering(method => {
            if (method === 'tab.create') return { pane_id: 'p1' };
            if (method === 'agent.start') return new Error('pane p1 is not an available shell');
            return null;
        });
        void store.newAgentTab(workspace, null, 'codex');
        await vi.runAllTimersAsync();
        expect(methods(calls).filter(m => m === 'agent.start')).toHaveLength(60);
        expect(calls.find(c => c.method === 'pane.send_text')?.params.text).toBe('codex');
        expect(methods(calls)).toContain('pane.send_keys');
    });

    it('types the command on a herdr without agent.start', async () => {
        const { store, calls } = storeAnswering(method => {
            if (method === 'tab.create') return { pane_id: 'p1' };
            if (method === 'agent.start') return new Error('unknown variant `agent.start`');
            return null;
        });
        void store.newAgentTab(workspace, null);
        await vi.runAllTimersAsync();
        expect(methods(calls).filter(m => m === 'agent.start')).toHaveLength(1);
        expect(calls.find(c => c.method === 'pane.send_text')?.params.text).toBe('claude');
    });
});

// Discord (oioio): the first message to a pi started from a new desktop chat
// failed with "agent … is not an active named agent" — herdr never calls a pi
// it started ready. The phone pasted it in instead; now the desktop does too.
describe('prompt', () => {
    it('pastes the message and presses Enter when herdr turns the prompt away', async () => {
        const { store, calls } = storeAnswering(method => (method === 'agent.prompt' ? new Error('agent wF:pA is not an active named agent') : null));
        await store.prompt({ id: 'p1' } as Parameters<AgentsStore['prompt']>[0], '你好');
        expect(methods(calls)).toEqual(['agent.prompt', 'pane.send_text', 'pane.send_keys']);
        expect(calls[1].params).toEqual({ pane_id: 'p1', text: '\x1b[200~你好\x1b[201~' });
        expect(calls[2].params).toEqual({ pane_id: 'p1', keys: ['enter'] });
    });

    it('pastes the message when herdr is older than agent.prompt (before 0.7.5)', async () => {
        const { store, calls } = storeAnswering(method =>
            method === 'agent.prompt' ? new Error('invalid request: unknown variant `agent.prompt`, expected one of `ping`') : null
        );
        await store.prompt({ id: 'p1' } as Parameters<AgentsStore['prompt']>[0], 'hi');
        expect(methods(calls)).toEqual(['agent.prompt', 'pane.send_text', 'pane.send_keys']);
    });

    it('still reports other errors', async () => {
        const { store, calls } = storeAnswering(method => (method === 'agent.prompt' ? new Error('pane p1 not found') : null));
        await expect(store.prompt({ id: 'p1' } as Parameters<AgentsStore['prompt']>[0], 'hi')).rejects.toThrow('pane p1 not found');
        expect(methods(calls)).toEqual(['agent.prompt']);
    });
});
