import { describe, expect, it } from 'vitest';
import { ACP_DYNAMIC_TOOL_NAME, ACPStepTracker, dedupTraceToolCalls, unwrapACPToolName, type ACPStepRecord } from './agentTracingService';

describe('ACP trace step tracking', () => {
    it('unwraps ACP dynamic tool names and deduplicates repeated updates', () => {
        expect(unwrapACPToolName(ACP_DYNAMIC_TOOL_NAME, { toolCallId: 'c1', toolName: 'Read', args: {} })).toBe('Read');
        expect(unwrapACPToolName(ACP_DYNAMIC_TOOL_NAME, JSON.stringify({ toolName: 'Bash' }))).toBe('Bash');
        expect(unwrapACPToolName('Edit', {})).toBe('Edit');

        const deduped = dedupTraceToolCalls([
            { toolCallId: 'c1', toolName: ACP_DYNAMIC_TOOL_NAME, input: { toolCallId: 'c1', toolName: 'c1', args: {} } },
            { toolCallId: 'c1', toolName: ACP_DYNAMIC_TOOL_NAME, input: { toolCallId: 'c1', toolName: 'Grep', args: {} } },
            { toolCallId: 'c2', toolName: ACP_DYNAMIC_TOOL_NAME, input: { toolCallId: 'c2', toolName: 'Read', args: {} } },
        ]);
        expect(deduped).toEqual([
            { toolCallId: 'c1', toolName: 'Grep' },
            { toolCallId: 'c2', toolName: 'Read' },
        ]);
    });

    it('segments multi-round ACP turns with accurate timestamps and ignores subagent child tools', () => {
        let now = 1000;
        const steps: ACPStepRecord[] = [];
        const parents: Record<string, string> = { child1: 'task1' };
        const tracker = new ACPStepTracker(
            s => steps.push(s),
            id => parents[id],
            () => now
        );

        tracker.observe({ type: 'text-delta', text: 'Inspecting.' });
        tracker.observe({ type: 'tool-input-start', id: 'c1', toolName: 'Read' });
        tracker.observe({
            type: 'tool-call',
            toolCallId: 'c1',
            toolName: ACP_DYNAMIC_TOOL_NAME,
            input: { toolCallId: 'c1', toolName: 'Read', args: {} },
        });
        tracker.observe({
            type: 'tool-call',
            toolCallId: 'c1',
            toolName: ACP_DYNAMIC_TOOL_NAME,
            input: { toolCallId: 'c1', toolName: 'Read', args: {} },
        });
        now = 1500;
        tracker.observe({ type: 'tool-result', toolCallId: 'c1' });

        now = 1800;
        tracker.observe({ type: 'tool-input-start', id: 'task1', toolName: 'Task' });
        tracker.observe({
            type: 'tool-call',
            toolCallId: 'task1',
            toolName: ACP_DYNAMIC_TOOL_NAME,
            input: { toolCallId: 'task1', toolName: 'Task', args: {} },
        });
        tracker.observe({ type: 'tool-input-start', id: 'child1', toolName: 'Bash' });
        tracker.observe({ type: 'tool-result', toolCallId: 'child1' });
        now = 2400;
        tracker.observe({ type: 'tool-result', toolCallId: 'task1' });

        now = 2600;
        tracker.observe({ type: 'text-delta', text: 'Done.' });
        const finalStep = tracker.finishStep({
            stepNumber: 0,
            finishReason: 'stop',
            rawFinishReason: 'end_turn',
            usage: { inputTokens: 8000, outputTokens: 200 },
            toolCalls: [],
            text: 'Inspecting.Done.',
        });
        steps.push(finalStep);

        expect(steps).toHaveLength(3);
        expect(steps[0]).toMatchObject({
            stepNumber: 0,
            finishReason: 'tool-calls',
            toolCalls: [{ toolCallId: 'c1', toolName: 'Read' }],
            text: 'Inspecting.',
            endedAtMs: 1500,
        });
        expect(steps[1]).toMatchObject({
            stepNumber: 1,
            finishReason: 'tool-calls',
            toolCalls: [{ toolCallId: 'task1', toolName: 'Task' }],
            text: '',
            endedAtMs: 2400,
        });
        expect(steps[2]).toMatchObject({
            stepNumber: 2,
            finishReason: 'stop',
            rawFinishReason: 'end_turn',
            toolCalls: [],
            text: 'Done.',
            usage: { inputTokens: 8000, outputTokens: 200 },
        });
    });

    it('does not emit a phantom reply step when a turn ends right after a tool call', () => {
        const steps: ACPStepRecord[] = [];
        const tracker = new ACPStepTracker(s => steps.push(s));
        tracker.observe({ type: 'tool-input-start', id: 'c1', toolName: 'Edit' });
        tracker.observe({ type: 'tool-result', toolCallId: 'c1' });
        tracker.observe({ type: 'reasoning-delta', text: '' });
        steps.push(
            tracker.finishStep({
                stepNumber: 0,
                finishReason: 'stop',
                rawFinishReason: 'end_turn',
                usage: { inputTokens: 1000, outputTokens: 50 },
            })
        );
        expect(steps).toHaveLength(1);
        expect(steps[0].toolCalls).toEqual([{ toolCallId: 'c1', toolName: 'Edit' }]);
    });
});
