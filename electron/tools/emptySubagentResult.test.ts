import { describe, expect, it } from 'vitest';
import { describeEmptySubagentResult, finalReportStep } from './emptySubagentResult';

describe('empty subagent result', () => {
    it('never answers with a content-free success', () => {
        const text = describeEmptySubagentResult({ toolNames: [], finishReason: 'stop', steps: 1 });
        // The old behaviour returned exactly this, which told the parent agent
        // nothing and read as "done" — the reported "completed but returned no
        // information".
        expect(text).not.toBe('Task completed successfully.');
        expect(text.toLowerCase()).toContain('without writing a final answer');
        expect(text.toLowerCase()).toContain('incomplete');
    });

    it('reports what the subagent actually did', () => {
        const text = describeEmptySubagentResult({ toolNames: ['Read', 'Read', 'Bash'], finishReason: 'stop', steps: 4 });
        expect(text).toContain('3 tool call(s)');
        expect(text).toContain('Read×2');
        expect(text).toContain('Bash');
        expect(text).toContain('4 step(s)');
    });

    it('calls out a truncated run, which needs a different fix than a re-run', () => {
        const text = describeEmptySubagentResult({ toolNames: [], finishReason: 'length', steps: 2 });
        expect(text).toContain('output limit');
    });
});

describe('final report step', () => {
    const history = [{ role: 'user', content: 'task' }];

    it('leaves every step before the last alone', () => {
        expect(finalReportStep(0, 100, history)).toBeNull();
        expect(finalReportStep(98, 100, history)).toBeNull();
    });

    it('reserves the last step for the report instead of another tool call', () => {
        const step = finalReportStep(99, 100, history);
        expect(step?.toolChoice).toBe('none');
        expect(step?.messages).toHaveLength(2);
        expect(step?.messages[0]).toBe(history[0]);
        expect(String(step?.messages[1].content)).toContain('final answer');
    });

    it('never takes away the only step of a one-step run', () => {
        expect(finalReportStep(0, 1, history)).toBeNull();
    });
});
