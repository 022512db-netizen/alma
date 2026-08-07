import { describe, expect, it } from 'vitest';
import { describeEmptySubagentResult } from './emptySubagentResult';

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
