import { describe, expect, it } from 'vitest';
import { matchesCronGenerationStop } from './cronGenerationOwnership';
describe('cron cancellation ownership', () => {
    it('does not cancel an unrelated user turn or a newer retry', () => {
        const stop = { cronRunId: 'run', cronAttemptId: 'first' };
        expect(matchesCronGenerationStop(stop)).toBe(false);
        expect(matchesCronGenerationStop(stop, { cronRunId: 'run', cronAttemptId: 'second' })).toBe(false);
        expect(matchesCronGenerationStop(stop, stop)).toBe(true);
        expect(matchesCronGenerationStop({}, {})).toBe(false);
    });
});
