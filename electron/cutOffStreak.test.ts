import { describe, expect, it } from 'vitest';
import { CutOffStreak, MAX_CUT_OFF_CONTINUES, cutOffStopMessage } from './cutOffStreak';

describe('CutOffStreak', () => {
    it('stops after MAX_CUT_OFF_CONTINUES cuts in a row', () => {
        const s = new CutOffStreak();
        for (let i = 0; i < MAX_CUT_OFF_CONTINUES; i++) expect(s.exceeded('Bash')).toBe(false);
        expect(s.exceeded('Bash')).toBe(true);
        expect(s.count).toBe(MAX_CUT_OFF_CONTINUES + 1);
    });
    it('resets on any other ending', () => {
        const s = new CutOffStreak();
        expect(s.exceeded('Bash')).toBe(false);
        expect(s.exceeded('Bash')).toBe(false);
        expect(s.exceeded(null)).toBe(false);
        expect(s.exceeded('Bash')).toBe(false);
    });
    it('names the tool and the count, and reads as no retryable error', () => {
        const m = cutOffStopMessage('Bash', 3);
        expect(m).toContain('Bash call was cut off 3 times');
        expect(m.toLowerCase()).not.toMatch(/network|econnreset|etimedout|fetch failed|429|50[0234]|rate limit|overloaded|terminated/);
    });
});
