import { describe, it, expect, beforeAll } from 'vitest';

// The per-tool timeout constants are read from env at module load, so set a short
// timeout BEFORE importing the module under test.
process.env.ALMA_TOOL_TIMEOUT_MS = '300';

type ToolHooksModule = typeof import('./toolHooks');
let wrapToolsWithHooks: ToolHooksModule['wrapToolsWithHooks'];
let toolHooksContext: ToolHooksModule['toolHooksContext'];

beforeAll(async () => {
    const mod = await import('./toolHooks');
    wrapToolsWithHooks = mod.wrapToolsWithHooks;
    toolHooksContext = mod.toolHooksContext;
});

function runWrapped(tools: Record<string, unknown>, name: string, input: unknown, signal?: AbortSignal): Promise<unknown> {
    const wrapped = wrapToolsWithHooks(tools);
    return toolHooksContext.runWithContext({ threadId: 't1', messageId: 'm1' }, () =>
        (wrapped[name] as { execute: (i: unknown, o: unknown) => Promise<unknown> }).execute(input, {
            toolCallId: 'tc1',
            abortSignal: signal,
        })
    );
}

describe('per-tool wall-clock timeout (Claude Code resilience)', () => {
    it('a hung tool yields a timeout error RESULT (not a hang) and aborts the tool', async () => {
        let childAborted = false;
        const tools = {
            hang: {
                // Never resolves — simulates a stuck tool.
                execute: (_input: unknown, opts: { abortSignal?: AbortSignal }) =>
                    new Promise(() => {
                        opts.abortSignal?.addEventListener('abort', () => {
                            childAborted = true;
                        });
                    }),
            },
        };

        const start = Date.now();
        const result = await runWrapped(tools, 'hang', {});
        const elapsed = Date.now() - start;

        expect(typeof result).toBe('string');
        expect(result as string).toContain('timed out');
        expect(elapsed).toBeGreaterThanOrEqual(250); // ~the 300ms cap
        expect(elapsed).toBeLessThan(2000); // crucially: did NOT hang
        expect(childAborted).toBe(true); // the tool's linked signal was aborted
    });

    it('a fast tool returns its real result, untouched by the timeout', async () => {
        const tools = { fast: { execute: async () => 'OK-RESULT-42' } };
        const result = await runWrapped(tools, 'fast', {});
        expect(String(result)).not.toContain('timed out');
        expect(String(result)).toContain('OK-RESULT-42');
    });
});
