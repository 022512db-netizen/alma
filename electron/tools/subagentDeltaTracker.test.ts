import { describe, expect, it, vi } from 'vitest';

// agentExecutor pulls in Electron at import time; the tracker itself is pure.
vi.mock('../headless/electron-shim', () => ({
    app: { getPath: () => '/tmp', isPackaged: false, isReady: () => true, on: vi.fn() },
    BrowserWindow: { getAllWindows: () => [] },
    ipcMain: { handle: vi.fn(), on: vi.fn() },
    screen: { getAllDisplays: () => [] },
    shell: {},
    session: { fromPartition: () => ({}) },
    // secretsService reads these at import time (the headless shim's keychain first).
    keychainSafeStorage: undefined,
    safeStorage: { isEncryptionAvailable: () => false },
}));

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Part = any;

// Importing agentExecutor drags in its whole module graph, which under a full
// parallel suite run takes longer than vitest's 5s default. The first test then
// times out mid-import and the rest see a half-initialised module
// ("SubagentDeltaTracker is not a constructor") — a red suite caused entirely
// by the clock. The tracker itself runs in milliseconds; the budget is for the
// import.
describe('SubagentDeltaTracker', { timeout: 30_000 }, () => {
    it.each(['output-available', 'output-error'])('streams ACP descriptions and %s once between text parts', async state => {
        const { SubagentDeltaTracker } = await import('./agentExecutor');
        const t = new SubagentDeltaTracker();
        const tool: Part = { type: 'dynamic-tool', toolName: 'Bash', toolCallId: 'acp-1', state: 'input-streaming', input: {} };
        const parts: Part[] = [{ type: 'text', text: '开始' }, tool];
        t.initializeWithParts(parts);
        tool.input.description = '核对任务结果';
        expect(t.computeDeltas('th', 'm', parts)).toMatchObject([
            { type: 'part_update', partIndex: 1, updates: { input: { description: '核对任务结果' } } },
        ]);
        tool.state = state;
        if (state === 'output-error') tool.errorText = 'failed';
        else tool.output = 'done';
        expect(t.computeDeltas('th', 'm', parts)).toMatchObject([
            { type: 'part_update', partIndex: 1, updates: { state, ...(tool.errorText ? { errorText: 'failed' } : { output: 'done' }) } },
        ]);
        expect(t.computeDeltas('th', 'm', parts)).toEqual([]);
        parts.push({ type: 'text', text: '结束' });
        expect(t.computeDeltas('th', 'm', parts)).toMatchObject([{ type: 'part_add', part: { text: '结束' } }]);
    });

    it('patches nested workpc arguments even when the SDK changes a description in place', async () => {
        const { SubagentDeltaTracker } = await import('./agentExecutor');
        const tracker = new SubagentDeltaTracker();
        const args = { command: 'pnpm typecheck', description: '检查文件' };
        const input = { ServerName: 'workpc', ToolName: 'workpc_run_command', Arguments: args };
        const parts: Part[] = [{ type: 'tool-执行命令', toolCallId: 'cmd', state: 'input-available', input }];
        tracker.initializeWithParts(parts);
        args.description = '检查类型';
        expect(tracker.computeDeltas('t', 'm', parts)).toMatchObject([{ type: 'part_update', updates: { input } }]);
        expect(tracker.computeDeltas('t', 'm', parts)).toEqual([]);
    });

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

    it('detects in-place mutation of the SAME live parts array (post de-clone regression)', async () => {
        // Since the readUIMessageStream de-clone, every yield is the SAME array
        // with the SAME part objects mutated in place. Holding references made
        // every comparison prev===curr — zero deltas, blank subagent cards
        // until completion (0.0.975 field report). Snapshots must catch it.
        const { SubagentDeltaTracker } = await import('./agentExecutor');
        const t = new SubagentDeltaTracker();

        const textPart: Part = { type: 'text', text: 'hel', state: 'streaming' };
        const live: Part[] = [textPart];
        t.initializeWithParts(live);

        // Mutate IN PLACE — same array, same object.
        textPart.text = 'hello world';
        const grown = t.computeDeltas('th', 'm', live);
        expect(grown.some(d => d.type === 'text_append' && (d as { text?: string }).text === 'lo world')).toBe(true);

        // In-place state flip must emit text_done.
        textPart.state = 'done';
        const done = t.computeDeltas('th', 'm', live);
        expect(done.some(d => d.type === 'text_done')).toBe(true);

        // Appending a new part to the SAME array must emit part_add...
        const toolPart: Part = { type: 'tool-Bash', toolCallId: 'c1', state: 'input-streaming', input: { command: 'l' } };
        live.push(toolPart);
        const added = t.computeDeltas('th', 'm', live);
        expect(added.some(d => d.type === 'part_add')).toBe(true);

        // ...and in-place input growth + output arrival must both be seen.
        toolPart.input.command = 'ls -la';
        const inputGrew = t.computeDeltas('th', 'm', live);
        expect(inputGrew.some(d => d.type === 'tool_input_append' && (d as { text?: string }).text === 's -la')).toBe(true);

        toolPart.state = 'output-available';
        toolPart.output = { stdout: 'file.txt' };
        const outputSet = t.computeDeltas('th', 'm', live);
        expect(outputSet.some(d => d.type === 'tool_output_set')).toBe(true);

        // Once seen, silence.
        expect(t.computeDeltas('th', 'm', live)).toHaveLength(0);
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
        const heavy: Part = { type: 'tool-Read', toolCallId: 'c1', state: 'output-available', input: {}, output: { image_base64: 'x'.repeat(50_000) } };
        t.initializeWithParts([heavy]);

        const spy = vi.spyOn(JSON, 'stringify');
        t.computeDeltas('th', 'm', [{ ...heavy }]);
        const heavyStringifies = spy.mock.calls.filter(c => JSON.stringify(c[0] ?? '').length > 10_000).length;
        spy.mockRestore();

        // Previously: one stringify to compare, then another for the snapshot,
        // plus a full JSON.parse(JSON.stringify()) deep clone.
        expect(heavyStringifies).toBeLessThanOrEqual(1);
    });

    it('emits a tool output delta when a large output is replaced, without serialising it', async () => {
        const { SubagentDeltaTracker } = await import('./agentExecutor');
        const t = new SubagentDeltaTracker();
        const big = (marker: string) => ({ image_base64: marker.repeat(60_000) });

        t.initializeWithParts([{ type: 'tool-Read', toolCallId: 'c1', state: 'output-available', input: {}, output: big('a') }]);

        const spy = vi.spyOn(JSON, 'stringify');
        const deltas = t.computeDeltas('th', 'm', [{ type: 'tool-Read', toolCallId: 'c1', state: 'output-available', input: {}, output: big('b') }]);
        const bigStringifies = spy.mock.calls.filter(c => {
            const v = c[0] as Record<string, unknown> | undefined;
            return typeof v?.image_base64 === 'string' && (v.image_base64 as string).length > 10_000;
        }).length;
        spy.mockRestore();

        // The change must still be reported...
        expect(deltas.some((d: Part) => d.type === 'tool_output_set')).toBe(true);
        // ...but comparing it must not serialise the payload.
        expect(bigStringifies).toBe(0);
    });

    it('does not re-emit an unchanged large output', async () => {
        const { SubagentDeltaTracker } = await import('./agentExecutor');
        const t = new SubagentDeltaTracker();
        const shared = { image_base64: 'z'.repeat(60_000) };
        t.initializeWithParts([{ type: 'tool-Read', toolCallId: 'c1', state: 'output-available', input: {}, output: shared }]);
        const deltas = t.computeDeltas('th', 'm', [{ type: 'tool-Read', toolCallId: 'c1', state: 'output-available', input: {}, output: shared }]);
        expect(deltas.filter((d: Part) => d.type === 'tool_output_set')).toHaveLength(0);
    });
});
