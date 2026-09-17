import { describe, expect, it, vi } from 'vitest';
import type { LanguageModel, ModelMessage, StepResult, ToolSet } from 'ai';
import { createSubagentCompactionStep, estimateSubagentContextTokens, subagentCompactionTrigger } from './subagentCompaction';

const fakeModel = { modelId: 'summary', provider: 'test' } as unknown as LanguageModel;

function toolStep(inputTokens: number, outputTokens: number, toolResultText: string, cacheReadTokens = 0): StepResult<ToolSet> {
    return {
        usage: { inputTokens, outputTokens, inputTokenDetails: { cacheReadTokens } },
        response: {
            messages: [
                { role: 'assistant', content: [{ type: 'tool-call', toolCallId: 'c1', toolName: 'Read', input: {} }] },
                { role: 'tool', content: [{ type: 'tool-result', toolCallId: 'c1', toolName: 'Read', output: { type: 'text', value: toolResultText } }] },
            ],
        },
    } as unknown as StepResult<ToolSet>;
}

const baseMessages: ModelMessage[] = [
    { role: 'user', content: 'read the docs' },
    { role: 'assistant', content: [{ type: 'tool-call', toolCallId: 'c1', toolName: 'Read', input: {} }] },
    { role: 'tool', content: [{ type: 'tool-result', toolCallId: 'c1', toolName: 'Read', output: { type: 'text', value: 'x'.repeat(4000) } }] },
];

describe('subagentCompactionTrigger', () => {
    it('is the threshold percent of the window, capped by the output reserve', () => {
        expect(subagentCompactionTrigger(64_000, 80, 4096)).toBe(51_200);
        expect(subagentCompactionTrigger(64_000, 95, 4096)).toBe(59_904);
        expect(subagentCompactionTrigger(64_000, 80)).toBe(32_000);
    });
});

describe('estimateSubagentContextTokens', () => {
    it('anchors on the previous request usage and adds only the new tool results', () => {
        const step = toolStep(40_000, 100, 'y'.repeat(4000));
        const { current, previous, usage } = estimateSubagentContextTokens(
            { steps: [step], stepNumber: 1, messages: baseMessages },
            { systemPrompt: 'sys', toolDefinitionTokens: 0 }
        );
        expect(usage?.inputTokens).toBe(40_000);
        expect(previous).toBe(40_100);
        expect(current).toBeGreaterThan(40_100);
        expect(current).toBeLessThan(40_100 + 2_000);
    });

    it('adds Anthropic-style disjoint cache reads', () => {
        const step = toolStep(1_000, 100, '', 39_000);
        const { previous } = estimateSubagentContextTokens(
            { steps: [step], stepNumber: 1, messages: baseMessages },
            { systemPrompt: '', toolDefinitionTokens: 0 }
        );
        expect(previous).toBe(40_100);
    });

    it('falls back to the heuristic without usage', () => {
        const { current, heuristic, usage } = estimateSubagentContextTokens(
            { steps: [], stepNumber: 1, messages: baseMessages },
            { systemPrompt: '', toolDefinitionTokens: 0 }
        );
        expect(usage).toBeUndefined();
        expect(current).toBe(heuristic);
    });
});

describe('createSubagentCompactionStep', () => {
    const compactedMessages: ModelMessage[] = [{ role: 'user', content: 'summary' }, ...baseMessages.slice(1)];
    const makeStep = (compact = vi.fn()) => {
        compact.mockResolvedValue({
            messages: compactedMessages,
            compactedCount: 1,
            summary: 'summary',
            originalTokenCount: 50_000,
            compactedTokenCount: 10_000,
        });
        const log = vi.fn();
        const step = createSubagentCompactionStep({
            label: 't1',
            contextWindow: 64_000,
            outputLimit: 4096,
            thresholdPercent: 80,
            keepRecentMessages: 4,
            systemPrompt: 'sys',
            toolDefinitionTokens: 500,
            summaryModel: fakeModel,
            compact: compact as never,
            log,
        });
        return { step, compact, log };
    };

    it('never compacts step 0', async () => {
        const { step, compact } = makeStep();
        await expect(step({ steps: [], stepNumber: 0, messages: baseMessages })).resolves.toBeUndefined();
        expect(compact).not.toHaveBeenCalled();
    });

    it('leaves a request under the trigger alone', async () => {
        const { step, compact } = makeStep();
        await expect(step({ steps: [toolStep(30_000, 50, 'short')], stepNumber: 1, messages: baseMessages })).resolves.toBeUndefined();
        expect(compact).not.toHaveBeenCalled();
    });

    it('compacts when the measured usage plus new tool results crosses the trigger', async () => {
        const { step, compact, log } = makeStep();
        const steps = [toolStep(50_000, 1_000, 'z'.repeat(2_000))];
        await expect(step({ steps, stepNumber: 1, messages: baseMessages })).resolves.toBe(compactedMessages);
        expect(compact).toHaveBeenCalledTimes(1);
        const options = compact.mock.calls[0][2];
        // 60% of the window minus the fixed overhead (sys prompt + tools).
        expect(options.targetTokenLimit).toBeLessThan(38_400);
        expect(options.targetTokenLimit).toBeGreaterThan(30_000);
        expect(options.model).toBe(fakeModel);
        expect(log.mock.calls.some(([line]) => /compacted 1 of 3 messages/.test(line))).toBe(true);
    });

    it('compacts when the previous request already overflowed even if the estimate says otherwise', async () => {
        const { step, compact } = makeStep();
        const steps = [toolStep(63_000, 100, '')];
        await expect(step({ steps, stepNumber: 1, messages: baseMessages })).resolves.toBe(compactedMessages);
        expect(compact).toHaveBeenCalledTimes(1);
    });

    it('waits two steps before compacting again', async () => {
        const { step, compact } = makeStep();
        const steps = [toolStep(60_000, 100, '')];
        await step({ steps, stepNumber: 3, messages: baseMessages });
        await expect(step({ steps, stepNumber: 4, messages: baseMessages })).resolves.toBeUndefined();
        await expect(step({ steps, stepNumber: 5, messages: baseMessages })).resolves.toBe(compactedMessages);
        expect(compact).toHaveBeenCalledTimes(2);
    });

    it('sends the uncompacted request when the compactor throws', async () => {
        const compact = vi.fn().mockRejectedValue(new Error('boom'));
        const log = vi.fn();
        const step = createSubagentCompactionStep({
            label: 't1',
            contextWindow: 64_000,
            outputLimit: 4096,
            thresholdPercent: 80,
            keepRecentMessages: 4,
            systemPrompt: '',
            toolDefinitionTokens: 0,
            summaryModel: fakeModel,
            compact: compact as never,
            log,
        });
        await expect(step({ steps: [toolStep(60_000, 100, '')], stepNumber: 1, messages: baseMessages })).resolves.toBeUndefined();
        expect(log.mock.calls.some(([line]) => /compaction failed.*boom/.test(line))).toBe(true);
    });
});
