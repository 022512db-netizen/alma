import { describe, expect, it, vi } from 'vitest';

// agentExecutor pulls in Electron at import time; the tracker itself is pure.
vi.mock('electron', () => ({
    app: { getPath: () => '/tmp', isPackaged: false, isReady: () => true, on: vi.fn() },
    BrowserWindow: { getAllWindows: () => [] },
    ipcMain: { handle: vi.fn(), on: vi.fn() },
    screen: { getAllDisplays: () => [] },
    shell: {},
    session: { fromPartition: () => ({}) },
}));

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Part = any;

describe('SubagentDeltaTracker', () => {
    it('does not re-emit parts that did not change, and emits the ones that did', async () => {
        const { SubagentDeltaTracker } = await import('./agentExecutor');
        const t = new SubagentDeltaTracker();

        const first: Part[] = [{ type: 'text', text: 'hello' }];
        t.initializeWithParts(first);

        // Same content, fresh objects (what a streaming SDK hands back).
        expect(t.computeDeltas('th', 'm', [{ type: 'text', text: 'hello' }])).toHaveLength(0);

        const grown = t.computeDeltas('th', 'm', [{ type: 'text', text: 'hello world' }]);
        expect(grown.length).toBeGreaterThan(0);

        // And the growth is not re-reported once seen.
        expect(t.computeDeltas('th', 'm', [{ type: 'text', text: 'hello world' }])).toHaveLength(0);
    });

    it('tracks newly added parts exactly once', async () => {
        const { SubagentDeltaTracker } = await import('./agentExecutor');
        const t = new SubagentDeltaTracker();
        t.initializeWithParts([{ type: 'text', text: 'a' }]);

        const added = t.computeDeltas('th', 'm', [
            { type: 'text', text: 'a' },
            { type: 'text', text: 'b' },
        ]);
        expect(added.filter((d: Part) => d.type === 'part_add')).toHaveLength(1);

        const again = t.computeDeltas('th', 'm', [
            { type: 'text', text: 'a' },
            { type: 'text', text: 'b' },
        ]);
        expect(again).toHaveLength(0);
    });

    it('stringifies each part once per chunk, not twice', async () => {
        const { SubagentDeltaTracker } = await import('./agentExecutor');
        const t = new SubagentDeltaTracker();

        // A part heavy enough that copying it per chunk is what OOMs the app.
        const heavy = { type: 'tool-Read', output: { image_base64: 'x'.repeat(50_000) } };
        t.initializeWithParts([heavy]);

        const spy = vi.spyOn(JSON, 'stringify');
        t.computeDeltas('th', 'm', [{ ...heavy }]);
        const heavyStringifies = spy.mock.calls.filter(c => JSON.stringify(c[0] ?? '').length > 10_000).length;
        spy.mockRestore();

        // Previously: one stringify to compare, then another for the snapshot,
        // plus a full JSON.parse(JSON.stringify()) deep clone.
        expect(heavyStringifies).toBeLessThanOrEqual(1);
    });
});
