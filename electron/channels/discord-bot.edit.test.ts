import { describe, expect, it } from 'vitest';
import { EDIT_TRIGGER_MAX_AGE_MS, editAddressesBot } from './discord-bot';

const base = { mentionedNow: true, mentionedBefore: false, alreadyHandled: false, ageMs: 6 * 60 * 1000 };

describe('editAddressesBot', () => {
    it('answers an edit that adds an @mention to an unanswered message', () => {
        expect(editAddressesBot(base)).toBe(true);
    });

    it('answers when the pre-edit message was not cached', () => {
        expect(editAddressesBot({ ...base, mentionedBefore: null })).toBe(true);
    });

    it('ignores edits without a mention', () => {
        expect(editAddressesBot({ ...base, mentionedNow: false })).toBe(false);
    });

    it('never answers a message that already mentioned the bot (e.g. an embed unfurl)', () => {
        expect(editAddressesBot({ ...base, mentionedBefore: true })).toBe(false);
    });

    it('never answers a message twice', () => {
        expect(editAddressesBot({ ...base, mentionedBefore: null, alreadyHandled: true })).toBe(false);
    });

    it('ignores edits to stale messages', () => {
        expect(editAddressesBot({ ...base, ageMs: EDIT_TRIGGER_MAX_AGE_MS })).toBe(false);
    });
});
