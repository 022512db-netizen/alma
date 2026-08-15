/**
 * Programmatic tool results must be full-fidelity (user report, 0.0.970):
 * a run_script sandbox called an MCP tool via almaTool(), parsed the returned
 * JSON, and found '...[alma compacted 228 chars]...' spliced mid-string —
 * cleanToolResult's model-context compaction had been applied to a result
 * that never reaches the model. The contract pinned here: an invocation
 * context with rawToolResults gets the exact result (secrets still redacted);
 * without the flag, the model-context compaction pipeline applies as before.
 */
import { describe, expect, it } from 'vitest';
import { toolHooksContext, wrapToolsWithHooks } from './toolHooks';
import { redactToolResult } from './toolResultCleaner';

// A payload large enough that the MCP-profile compactor would mangle it.
const bigJson = JSON.stringify({
    items: Array.from({ length: 4000 }, (_, i) => ({ id: i, role: 'assistant', text: `line ${i} of machine-readable output` })),
});
const mcpResult = { content: [{ type: 'text', text: bigJson }] };

const makeTools = () =>
    wrapToolsWithHooks({
        'yt-dlp__search': {
            description: 'fake mcp tool',
            execute: async () => structuredClone(mcpResult),
        },
    }) as { 'yt-dlp__search': { execute: (input: unknown, opts: unknown) => Promise<unknown> } };

describe('rawToolResults invocation context', () => {
    it('delivers the exact payload to programmatic callers — no compaction markers', async () => {
        const tools = makeTools();
        const result = (await toolHooksContext.runWithContext({ threadId: 't', messageId: 'm', rawToolResults: true }, () =>
            tools['yt-dlp__search'].execute({}, { toolCallId: 'ptc-1' })
        )) as { content: Array<{ text: string }> };

        expect(result.content[0].text).toBe(bigJson);
        expect(JSON.stringify(result)).not.toContain('alma compacted');
        // Round-trip: the sandbox's JSON.parse must succeed.
        expect(() => JSON.parse(result.content[0].text)).not.toThrow();
    });

    it('still compacts for model-context invocations (no flag)', async () => {
        const tools = makeTools();
        const result = await toolHooksContext.runWithContext({ threadId: 't', messageId: 'm' }, () =>
            tools['yt-dlp__search'].execute({}, { toolCallId: 'call-1' })
        );
        expect(JSON.stringify(result)).toContain('alma compacted');
    });

    it('redactToolResult scrubs secrets without altering structure', () => {
        const input = { content: [{ type: 'text', text: 'token=ghp_0123456789abcdefghijklmnopqrstuvwxyzAB rest' }] };
        const out = redactToolResult(input) as typeof input;
        expect(out.content[0].text).not.toContain('ghp_0123456789');
        expect(out.content[0].type).toBe('text');
    });
});
