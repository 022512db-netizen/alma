import { describe, expect, it } from 'vitest';
import type { SprintCriterion } from '../../shared/lib/agentCrew';
import { gradeEvaluation, settleEvaluation } from './harnessGrading';

const criteria: SprintCriterion[] = [
    { id: 'A', description: 'a', threshold: 70, weight: 1 },
    { id: 'B', description: 'b', threshold: 70, weight: 1 },
];
const grade = (criterionId: string, passed: unknown, score: unknown = 90) => ({ criterionId, passed, score, feedback: 'ok' });

describe('gradeEvaluation', () => {
    it('passes a complete, consistent report', () => {
        expect(gradeEvaluation(criteria, { grades: [grade('A', true), grade('B', true)], overallPassed: true }).overallPassed).toBe(true);
    });

    it('fails an empty report', () => {
        expect(gradeEvaluation(criteria, { grades: [], overallPassed: true }).overallPassed).toBe(false);
    });

    it('fails a report that skips a criterion', () => {
        const result = gradeEvaluation(criteria, { grades: [grade('A', true)] });
        expect(result.overallPassed).toBe(false);
        expect(result.grades.map(g => [g.criterionId, g.passed])).toEqual([
            ['A', true],
            ['B', false],
        ]);
    });

    it('ignores overallPassed: true over a failed grade', () => {
        expect(gradeEvaluation(criteria, { grades: [grade('A', true), grade('B', false)], overallPassed: true }).overallPassed).toBe(false);
    });

    it('does not read the string "false" as a pass', () => {
        expect(gradeEvaluation(criteria, { grades: [grade('A', true), grade('B', 'false')] }).overallPassed).toBe(false);
    });

    it('fails a criterion graded twice, and one scored under its threshold', () => {
        expect(gradeEvaluation(criteria, { grades: [grade('A', true), grade('A', false), grade('B', true)] }).grades[0].passed).toBe(false);
        expect(gradeEvaluation(criteria, { grades: [grade('A', true, 60), grade('B', true)] }).overallPassed).toBe(false);
    });

    it('respects an evaluator that says the sprint failed', () => {
        expect(gradeEvaluation(criteria, { grades: [grade('A', true), grade('B', true)], overallPassed: false }).overallPassed).toBe(false);
    });
});

describe('settleEvaluation', () => {
    const passing = { grades: [grade('A', true), grade('B', true)], overallPassed: true, feedbackSummary: 'good' };

    it('fails a failed evaluator run even when a passing report is on disk', () => {
        const result = settleEvaluation(criteria, { success: false, error: 'timeout' }, passing, '/m/evaluation-1.json');
        expect(result.overallPassed).toBe(false);
        expect(result.grades.every(g => !g.passed)).toBe(true);
        expect(result.feedbackSummary).toContain('timeout');
    });

    it('fails a successful run that wrote no report', () => {
        expect(settleEvaluation(criteria, { success: true }, null, '/m/evaluation-1.json').overallPassed).toBe(false);
    });

    it('grades the report of a successful run', () => {
        expect(settleEvaluation(criteria, { success: true }, passing, '/m/evaluation-1.json')).toMatchObject({ overallPassed: true, feedbackSummary: 'good' });
    });
});
