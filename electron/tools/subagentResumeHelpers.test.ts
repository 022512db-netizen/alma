import { describe, expect, it } from 'vitest';
import {
    extractSubagentDbTranscriptMessages,
    findTaskToolCallIdInParts,
    isTaskToolPartRecord,
    matchUnprefixedInEnabledModels,
    resolveResumeModelCandidates,
} from './subagentResumeHelpers';
import {
    clearSubagentContextForThread,
    getSubagentContextForThread,
    releaseSubagentContextForThread,
    setSubagentContextForThread,
    type SubagentRuntimeContext,
} from './subagentContext';
import { isAgentRunning, trackRunningAgent, waitForAgent } from './agentExecutor';
import { isTaskAgentRunning } from './taskManager';

describe('subagentResumeHelpers', () => {
    it('recognizes static and dynamic Task/Agent tool parts', () => {
        expect(isTaskToolPartRecord({ type: 'tool-Task' })).toBe(true);
        expect(isTaskToolPartRecord({ type: 'tool-Agent' })).toBe(true);
        expect(isTaskToolPartRecord({ type: 'dynamic-tool', toolName: 'Task' })).toBe(true);
        expect(isTaskToolPartRecord({ type: 'dynamic-tool', toolName: 'Agent' })).toBe(true);
        expect(isTaskToolPartRecord({ type: 'dynamic-tool', toolName: 'Bash' })).toBe(false);
        expect(isTaskToolPartRecord({ type: 'tool-Read' })).toBe(false);
    });

    it('finds toolCallId across tool-Task and dynamic-tool with camelCase or snake_case taskId', () => {
        const parts = [
            { type: 'text', text: 'working' },
            { type: 'tool-Task', toolCallId: 'call-1', state: 'output-error', output: { taskId: 'task-a' } },
            { type: 'dynamic-tool', toolName: 'Task', toolCallId: 'call-2', state: 'output-available', output: { task_id: 'task-b' } },
            { type: 'tool-Agent', toolCallId: 'call-3', state: 'output-error', output: { taskId: 'task-c' } },
        ];
        expect(findTaskToolCallIdInParts(parts, 'task-a')).toBe('call-1');
        expect(findTaskToolCallIdInParts(parts, 'task-b')).toBe('call-2');
        expect(findTaskToolCallIdInParts(parts, 'task-c')).toBe('call-3');
        expect(findTaskToolCallIdInParts(parts, 'missing')).toBeNull();
    });

    it('matches bare model IDs and aliases against enabledModels (including OAuth/plugin providers)', () => {
        const enabled = [
            'claude-sub:claude-sonnet-4-6',
            'plugin:openai-codex-auth:openai-codex:gpt-5.4',
            'anthropic:claude-opus-4-6',
        ];
        expect(matchUnprefixedInEnabledModels('gpt-5.4', enabled)).toBe('plugin:openai-codex-auth:openai-codex:gpt-5.4');
        expect(matchUnprefixedInEnabledModels('sonnet', enabled)).toBe('claude-sub:claude-sonnet-4-6');
        expect(matchUnprefixedInEnabledModels('opus', enabled)).toBe('anthropic:claude-opus-4-6');
        expect(matchUnprefixedInEnabledModels('unknown-model', enabled)).toBeNull();
    });

    it('orders and deduplicates model candidates with unprefixed and fallback resolution', () => {
        const candidates = resolveResumeModelCandidates({
            originalTaskModel: 'sonnet',
            threadModel: 'claude-sub:claude-sonnet-4-6',
            fallbackModel: 'anthropic:claude-opus-4-6',
            resolveUnprefixed: () => null,
            enabledModels: ['claude-sub:claude-sonnet-4-6', 'anthropic:claude-opus-4-6'],
        });
        expect(candidates).toEqual([
            {
                modelString: 'claude-sub:claude-sonnet-4-6',
                providerId: 'claude-sub',
                modelId: 'claude-sonnet-4-6',
                fromOriginalTask: true,
            },
            {
                modelString: 'anthropic:claude-opus-4-6',
                providerId: 'anthropic',
                modelId: 'claude-opus-4-6',
                fromOriginalTask: false,
            },
        ]);
    });

    it('falls back to thread and automated fallback when originalTaskModel is unset or unresolvable', () => {
        const candidates = resolveResumeModelCandidates({
            originalTaskModel: 'nonexistent-bare-model',
            threadModel: null,
            fallbackModel: 'plugin:openai-codex-auth:openai-codex:gpt-5.4',
            resolveUnprefixed: () => null,
            enabledModels: ['plugin:openai-codex-auth:openai-codex:gpt-5.4'],
        });
        expect(candidates).toEqual([
            {
                modelString: 'plugin:openai-codex-auth:openai-codex:gpt-5.4',
                providerId: 'plugin:openai-codex-auth:openai-codex',
                modelId: 'gpt-5.4',
                fromOriginalTask: false,
            },
        ]);
    });

    it('extracts DB subagent transcript fallback when disk JSONL is absent', () => {
        const rows = [
            {
                message: {
                    id: 'subagent-task-1-1700000000000',
                    role: 'assistant',
                    parts: [
                        { type: 'text', text: 'Checking files...' },
                        { type: 'tool-Read', state: 'output-available', input: { file_path: 'a.ts' } },
                        { type: 'tool-Bash', state: 'output-error', input: { command: 'pnpm test' }, errorText: 'Generation stopped' },
                    ],
                },
                createdAt: '2026-12-15T00:00:00.000Z',
                metadata: { subagentTaskId: 'task-1' },
            },
            {
                message: { id: 'subagent-other-1700000000001', role: 'assistant', parts: [{ type: 'text', text: 'ignore me' }] },
                createdAt: '2026-12-15T00:01:00.000Z',
                metadata: { subagentTaskId: 'other' },
            },
        ];

        const msgs = extractSubagentDbTranscriptMessages(rows, 'task-1', id => /^subagent-(.+)-(\d+)$/.exec(id)?.[1] ?? null);
        expect(msgs).toHaveLength(1);
        expect(msgs[0].role).toBe('assistant');
        expect(msgs[0].content).toContain('Checking files...');
        expect(msgs[0].content).toContain('[tool:Read output-available]');
        expect(msgs[0].content).toContain('error=Generation stopped');
    });
});

describe('async resume context & running-agent lifecycle', () => {
    it('releaseSubagentContextForThread only releases its own context', () => {
        const ctx1: SubagentRuntimeContext = { threadId: 'th-ctx', currentMessageId: 'm1', broadcastSubagentEvent: () => {} };
        const ctx2: SubagentRuntimeContext = { threadId: 'th-ctx', currentMessageId: 'm2', broadcastSubagentEvent: () => {} };

        setSubagentContextForThread('th-ctx', ctx1);
        setSubagentContextForThread('th-ctx', ctx2);
        // Earlier resumed run finishing must NOT wipe a newer turn's context.
        releaseSubagentContextForThread('th-ctx', ctx1);
        expect(getSubagentContextForThread('th-ctx')).toBe(ctx2);

        releaseSubagentContextForThread('th-ctx', ctx2);
        expect(getSubagentContextForThread('th-ctx')).toBeNull();
        clearSubagentContextForThread('th-ctx');
    });

    it('trackRunningAgent registers and cleans up running state for async resumed runs', async () => {
        let resolveRun!: (value: { success: boolean; result: string }) => void;
        const runPromise = new Promise<{ success: boolean; result: string }>(r => {
            resolveRun = r;
        });

        trackRunningAgent('resumed-async-1', runPromise);
        expect(isAgentRunning('resumed-async-1')).toBe(true);
        expect(isTaskAgentRunning('resumed-async-1')).toBe(true);

        resolveRun({ success: true, result: 'finished' });
        const waited = await waitForAgent('resumed-async-1', 1000);
        expect(waited).toEqual({ success: true, result: 'finished' });

        // Let .finally() microtask settle
        await Promise.resolve();
        expect(isAgentRunning('resumed-async-1')).toBe(false);
        expect(isTaskAgentRunning('resumed-async-1')).toBe(false);
    });
});
