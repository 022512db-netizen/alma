import { describe, expect, it, vi } from 'vitest';
import {
    ToolGroupSummaryManager,
    cleanToolGroupSummary,
    normalizeToolName,
    toolGroupSegmentKey,
    type ToolGroupSummaryStore,
} from './tool-group-summary';
import type { ToolGroupSummaryText } from './database-schema';

function makeMemoryStore(): ToolGroupSummaryStore & { rows: Map<string, ToolGroupSummaryText> } {
    const rows = new Map<string, ToolGroupSummaryText>();
    return {
        rows,
        getOne: key => rows.get(key) ?? null,
        getBatch: keys => {
            const out: Record<string, ToolGroupSummaryText> = {};
            for (const k of keys) {
                const hit = rows.get(k);
                if (hit) out[k] = hit;
            }
            return out;
        },
        upsert: entry => {
            rows.set(entry.segmentKey, entry.summaries);
        },
    };
}

describe('tool-group-summary', () => {
    it('computes deterministic SHA-256 segment keys matching Go', () => {
        const k1 = toolGroupSegmentKey('herdr', ['agy:1:0', 'agy:2:0']);
        const k2 = toolGroupSegmentKey('herdr', [' agy:1:0 ', '', 'agy:2:0']);
        expect(k1).toBe('herdr:e43acf8b7131a4a5');
        expect(k1).toBe(k2);
        expect(toolGroupSegmentKey('alma', ['call-1', 'call-2'])).toBe('alma:2ed1c6d10b2a82e1');
        expect(k1).toMatch(/^herdr:[0-9a-f]{16}$/);
        expect(toolGroupSegmentKey('alma', ['agy:1:0', 'agy:2:0'])).not.toBe(k1);
        expect(toolGroupSegmentKey('herdr', [])).toBe('');
    });

    it('normalizes MCP and agent wrapper tool names', () => {
        expect(normalizeToolName('mcp_tools_bash')).toBe('Bash');
        expect(normalizeToolName('mcp_tools_read')).toBe('Read');
        expect(normalizeToolName('mcp_tools_codemode')).toBe('Codemode');
        expect(normalizeToolName('default_api:run_command')).toBe('Bash');
        expect(normalizeToolName('mcp__magpie__search')).toBe('magpie/search');
    });

    it('cleans model JSON and rejects generic filler', () => {
        const got = cleanToolGroupSummary('```json\n{"en":"Inspect **step folding**.","zh":"标题：排查折叠行逻辑。","ja":"折りたたみ処理を確認"}\n```');
        expect(got).toEqual({
            en: 'Inspect step folding',
            zh: '排查折叠行逻辑',
            ja: '折りたたみ処理を確認',
            ru: 'Inspect step folding',
        });
        expect(cleanToolGroupSummary('{"en":"1 other step","zh":"工具调用"}')).toBeNull();
    });

    it('gives older desktops a temporary ACP caption without caching it or exposing the command', async () => {
        const store = makeMemoryStore();
        const args = { command: 'RAW_COMMAND', description: '检查类型' };
        const input = { ServerName: 'workpc', ToolName: 'workpc_run_command', Arguments: args };
        const parts = [{ type: 'tool-执行 RAW_COMMAND', input, toolCallId: 'a' }];
        store.getMessage = () => ({ threadId: 'th', message: { role: 'assistant', parts } });
        const mgr = new ToolGroupSummaryManager({ store, hasModel: async () => false });
        const key = toolGroupSegmentKey('alma', ['a']);
        const batch = [{ segmentKey: key, messageId: 'm', toolCallIds: ['a'] }];
        expect((await mgr.resolveAlmaBatch('th', batch)).summaries[key]?.zh).toBe('检查类型');
        expect((await mgr.resolveAlmaBatch('other', batch)).summaries).toEqual({});
        args.description = '';
        expect((await mgr.resolveAlmaBatch('th', batch)).summaries[key]?.zh).toBe('执行命令');
        expect((await mgr.resolveAlmaBatch('th', batch, false)).summaries).toEqual({});
        expect(store.rows.size).toBe(0);
    });

    it('uses structured ACP call descriptions instead of raw command titles for native summaries', async () => {
        const store = makeMemoryStore();
        const envelope = { ServerName: 'workpc', ToolName: 'workpc_run_command', Arguments: { command: 'RAW_COMMAND', description: '核对模型解析' } };
        const parts = [
            { type: 'tool-执行 RAW_COMMAND', input: envelope, toolCallId: 'a' },
            { type: 'dynamic-tool', toolName: '执行 RAW_COMMAND', input: { args: envelope }, toolCallId: 'b', state: 'output-error' },
        ];
        store.getMessage = () => ({ threadId: 'th', message: { role: 'assistant', parts } });
        const generate = vi.fn(async (_system: string, prompt: string) => {
            expect(prompt).not.toContain('RAW_COMMAND');
            return { text: '{"zh":"核对模型解析"}', model: 'test' };
        });
        const mgr = new ToolGroupSummaryManager({ store, generate, hasModel: async () => true });
        const key = toolGroupSegmentKey('alma', ['a', 'b']);
        await mgr.resolveAlmaBatch('th', [{ segmentKey: key, messageId: 'm', toolCallIds: ['a', 'b'] }], true);
        await mgr.waitIdle();
        expect(generate).toHaveBeenCalledTimes(1);
        expect(generate.mock.calls[0][1]).toContain('2. Bash — 核对模型解析 [failed]');
        expect(generate.mock.calls[0][1]).not.toContain('RAW_COMMAND');
    });

    it('persists once and reuses without calling the tool model again', async () => {
        const store = makeMemoryStore();
        const generate = vi.fn(async () => ({
            text: '{"en":"Inspect git history","zh":"检查提交历史","ja":"履歴を確認","ru":"Проверить историю"}',
            model: 'openai:mini',
        }));
        const events: Array<{ segmentKey: string; zh: string }> = [];
        const mgr = new ToolGroupSummaryManager({
            store,
            generate,
            hasModel: async () => true,
            onHerdrSummary: p => events.push({ segmentKey: p.segmentKey, zh: p.summaries.zh }),
        });

        const key = toolGroupSegmentKey('herdr', ['t1', 't2']);
        const req = [{ segmentKey: key, tools: [{ id: 't1', name: 'mcp_tools_bash', summary: 'git log' }] }];
        const first = await mgr.resolveHerdrBatch('p1', 's1', req, true);
        expect(first.summaries).toEqual({});
        expect(first.pending).toEqual([key]);
        await mgr.waitIdle();

        expect(generate).toHaveBeenCalledTimes(1);
        expect(events).toEqual([{ segmentKey: key, zh: '检查提交历史' }]);

        const second = await mgr.resolveHerdrBatch('p1', 's1', req, true);
        expect(second.pending).toEqual([]);
        expect(second.summaries[key]?.zh).toBe('检查提交历史');
        expect(generate).toHaveBeenCalledTimes(1);
    });
});
