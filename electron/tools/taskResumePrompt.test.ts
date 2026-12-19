import { describe, expect, it } from 'vitest';
import { RESUME_ANSWER_LIMIT, resumedTaskPrompt } from './taskManager';

// A resume tells the agent what it was asked and what it answered, so a
// finished named agent can answer for its own run (Discord: jujuxia, issue
// #786). The same text as server-go TestResumedTaskPrompt.
describe('resumedTaskPrompt', () => {
    it('carries the earlier instructions and answer before the follow-up', () => {
        const got = resumedTaskPrompt(
            'card 7Q, seal OWL; return the card and 6*7',
            { success: true, result: '7Q 42', completedAt: 'c' },
            'the card, the seal, and your product + 5'
        );
        expect(got).toBe(
            'You are continuing your own earlier run of this task. Below is what you were asked then and what you answered; treat it as your memory of that run.\n\n' +
                '<earlier_run>\n<instructions>\ncard 7Q, seal OWL; return the card and 6*7\n</instructions>\n<your_answer>\n7Q 42\n</your_answer>\n</earlier_run>\n\n' +
                'Follow-up instructions:\n\nthe card, the seal, and your product + 5'
        );
    });

    it('says how a failed run ended', () => {
        const got = resumedTaskPrompt('p', { success: false, result: '', error: 'boom', completedAt: 'c' }, 'go on');
        expect(got).toContain('<how_it_ended>\nThe run stopped before it finished: boom\n');
    });

    it('is the follow-up alone without an earlier prompt', () => {
        expect(resumedTaskPrompt('  ', undefined, 'go on')).toBe('go on');
    });

    it('cuts a long answer at the limit', () => {
        const got = resumedTaskPrompt('p', { success: true, result: 'a'.repeat(RESUME_ANSWER_LIMIT + 5), completedAt: 'c' }, 'f');
        expect(got).toContain('a'.repeat(RESUME_ANSWER_LIMIT) + '\n[…cut]\n</your_answer>');
        expect(got).not.toContain('a'.repeat(RESUME_ANSWER_LIMIT + 1));
    });
});
