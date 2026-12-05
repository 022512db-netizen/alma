/**
 * Turn the evaluator's JSON report into grades the harness can trust.
 *
 * The verdict is computed here from the contract, never taken from the report:
 * every criterion must be graded exactly once, with a real boolean `passed`
 * and a score that meets its threshold. A missing, duplicated or malformed
 * grade fails its criterion, so an empty report, a skipped criterion or an
 * `overallPassed: true` over a failed grade cannot pass a sprint (Discord: Been).
 */
import type { SprintCriterion, SprintGrade } from '../../shared/lib/agentCrew';

export function gradeEvaluation(criteria: SprintCriterion[], report: unknown): { grades: SprintGrade[]; overallPassed: boolean } {
    const reported = (report as { grades?: unknown } | null)?.grades;
    const entries = Array.isArray(reported) ? reported.filter((g): g is Record<string, unknown> => !!g && typeof g === 'object') : [];

    const grades = criteria.map((criterion): SprintGrade => {
        const matches = entries.filter(g => g.criterionId === criterion.id);
        const fail = (feedback: string): SprintGrade => ({ criterionId: criterion.id, passed: false, score: 0, feedback });
        if (matches.length === 0) return fail('The evaluator did not grade this criterion.');
        if (matches.length > 1) return fail('The evaluator graded this criterion more than once.');
        const g = matches[0];
        const score = typeof g.score === 'number' && Number.isFinite(g.score) ? g.score : null;
        const feedback = typeof g.feedback === 'string' && g.feedback ? g.feedback : 'No feedback provided';
        if (typeof g.passed !== 'boolean' || score === null) {
            return { ...fail(`The evaluator's grade is malformed (passed must be a boolean, score a number). ${feedback}`), score: score ?? 0 };
        }
        return { criterionId: criterion.id, passed: g.passed && score >= criterion.threshold, score, feedback };
    });

    const reportedOverall = (report as { overallPassed?: unknown } | null)?.overallPassed;
    const overallPassed = grades.length > 0 && grades.every(g => g.passed) && reportedOverall !== false;
    return { grades, overallPassed };
}

/**
 * Decide an attempt's evaluation from the evaluator run and the report it was
 * asked to write. A run that failed has no report, whatever file is on disk:
 * report names repeat across a resumed mission, so an older passing report
 * could otherwise stand in for a failed evaluation (Discord: Been).
 */
export function settleEvaluation(
    criteria: SprintCriterion[],
    run: { success: boolean; error?: string },
    report: unknown,
    reportPath: string
): { grades: SprintGrade[]; overallPassed: boolean; feedbackSummary: string | null } {
    const failAll = (feedback: string, feedbackSummary: string) => ({
        grades: criteria.map(c => ({ criterionId: c.id, passed: false, score: 0, feedback })),
        overallPassed: false,
        feedbackSummary,
    });
    if (!run.success) {
        return failAll('The evaluator run failed.', `The evaluator run failed${run.error ? `: ${run.error}` : ''}.`);
    }
    if (!Array.isArray((report as { grades?: unknown } | null)?.grades)) {
        return failAll('Evaluator did not write evaluation file.', `Evaluator did not write ${reportPath}. Ensure the evaluator uses the Write tool.`);
    }
    const summary = (report as { feedbackSummary?: unknown }).feedbackSummary;
    return { ...gradeEvaluation(criteria, report), feedbackSummary: typeof summary === 'string' && summary ? summary : null };
}
