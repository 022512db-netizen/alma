import { describe, expect, it } from 'vitest';
import { budgetNote, budgetStep, describeEmptySubagentResult, finalReportStep } from './emptySubagentResult';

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

describe('step budget note (alma-releases#71, Discord: Sloan)', () => {
    const history = [{ role: 'user', content: 'task' }];

    it('says nothing before the last fifth, on the report step, or for small budgets', () => {
        expect(budgetNote(79, 100)).toBeNull();
        expect(budgetNote(99, 100)).toBeNull();
        expect(budgetNote(5, 9)).toBeNull();
        expect(budgetStep(10, 100, history)).toBeNull();
    });

    it('tells the run how many tool steps are left over the last fifth (same text as Go budgetNote)', () => {
        expect(budgetNote(80, 100)).toBe(
            'Step budget: this is step 81 of 100. 19 more step(s) may call tools; after that you must write your final answer. ' +
                'Lock in finished work first — for code, run the checks and save (or commit, if your task asks for commits) what is done — before starting anything new.'
        );
        expect(budgetNote(98, 100)).toContain('1 more step(s)');
        expect(budgetNote(8, 11)).not.toBeNull();
        expect(budgetNote(7, 11)).toBeNull();
        const step = budgetStep(90, 100, history);
        expect(step?.toolChoice).toBeUndefined();
        expect(step?.messages).toHaveLength(2);
        expect(String(step?.messages[1].content)).toContain('step 91 of 100');
    });

    it('keeps the report step', () => {
        expect(budgetStep(99, 100, history)?.toolChoice).toBe('none');
    });
});
