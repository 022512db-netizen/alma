export interface CronGenerationIdentity {
    cronRunId?: unknown;
    cronAttemptId?: unknown;
}

export function matchesCronGenerationStop(expected: CronGenerationIdentity, active?: CronGenerationIdentity): boolean {
    return (
        typeof expected.cronRunId === 'string' &&
        typeof expected.cronAttemptId === 'string' &&
        expected.cronRunId === active?.cronRunId &&
        expected.cronAttemptId === active?.cronAttemptId
    );
}
