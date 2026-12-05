import { describe, expect, it } from 'vitest';
import { isHerdrFollowUpThread } from './herdrFollowUp';

describe('isHerdrFollowUpThread (X: @khoilv)', () => {
    it('hides flagged and legacy herdr follow-ups', () => {
        expect(isHerdrFollowUpThread({ title: 'herdr · alma', metadata: { personalRun: { kind: 'dispatch', herdrFollowUp: true } } })).toBe(true);
        expect(isHerdrFollowUpThread({ title: 'herdr · alma', metadata: { personalRun: { kind: 'dispatch' } } })).toBe(true);
        expect(isHerdrFollowUpThread({ title: 'herdr', metadata: { personalRun: { kind: 'dispatch' } } })).toBe(true);
    });
    it('keeps every other thread', () => {
        expect(isHerdrFollowUpThread({ title: 'Fix the build', metadata: { personalRun: { kind: 'dispatch' } } })).toBe(false);
        expect(isHerdrFollowUpThread({ title: 'herdr · notes', metadata: null })).toBe(false);
        expect(isHerdrFollowUpThread({ title: 'herdr · notes', metadata: {} })).toBe(false);
    });
});
