import { describe, expect, it } from 'vitest';
import { relockWhenPhoneLeaves, relockWhenPhoneLeavesIn } from './screen-relock';

describe('relockWhenPhoneLeaves', () => {
    it('re-locks by default', () => {
        expect(relockWhenPhoneLeaves(undefined)).toBe(true);
        expect(relockWhenPhoneLeaves({})).toBe(true);
        expect(relockWhenPhoneLeaves({ screen: {} })).toBe(true);
        expect(relockWhenPhoneLeaves({ screen: null })).toBe(true);
        expect(relockWhenPhoneLeaves({ screen: { relockWhenPhoneLeaves: true } })).toBe(true);
    });

    it('leaves the computer unlocked only when turned off', () => {
        expect(relockWhenPhoneLeaves({ screen: { relockWhenPhoneLeaves: false } })).toBe(false);
        // Not a boolean false: the safe side, locked again.
        expect(relockWhenPhoneLeaves({ screen: { relockWhenPhoneLeaves: 0 } })).toBe(true);
        expect(relockWhenPhoneLeaves({ screen: { relockWhenPhoneLeaves: 'false' } })).toBe(true);
    });

    it('reads the stored settings JSON, re-locking when it cannot', () => {
        expect(relockWhenPhoneLeavesIn(JSON.stringify({ screen: { relockWhenPhoneLeaves: false } }))).toBe(false);
        expect(relockWhenPhoneLeavesIn(JSON.stringify({ general: {} }))).toBe(true);
        expect(relockWhenPhoneLeavesIn(undefined)).toBe(true);
        expect(relockWhenPhoneLeavesIn('{not json')).toBe(true);
    });
});
