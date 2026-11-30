import { describe, expect, it } from 'vitest';
import { ackReactions, applyReactionOp, isValidReactionEmoji, MAX_REACTIONS_PER_MESSAGE, normalizeReactions } from './messageReactions';

const T = '2026-11-04T00:00:00.000Z';

describe('isValidReactionEmoji', () => {
    it('accepts single, skin-toned, ZWJ and flag emoji', () => {
        for (const e of ['👍', '❤️', '😂', '🎉', '🔥', '👀', '👍🏽', '👨‍👩‍👧', '🇯🇵']) expect(isValidReactionEmoji(e)).toBe(true);
    });
    it('rejects text, whitespace, empty and oversized values', () => {
        for (const e of ['', ' ', 'ok', ' 👍', '👍 ', '👍 👍', 'a'.repeat(40), '🔥'.repeat(20), 1, null, undefined]) {
            expect(isValidReactionEmoji(e)).toBe(false);
        }
    });
});

describe('applyReactionOp', () => {
    it('adds in first-added order and stamps the time', () => {
        const a = applyReactionOp(undefined, '👍', 'add', T)!;
        const b = applyReactionOp(a, '🔥', 'add', T)!;
        expect(b).toEqual([
            { emoji: '👍', reactedAt: T },
            { emoji: '🔥', reactedAt: T },
        ]);
    });

    it('is idempotent: a retried add or remove never flips the state back', () => {
        const once = applyReactionOp([], '👍', 'add', T)!;
        expect(applyReactionOp(once, '👍', 'add', 'later')).toEqual(once);
        const gone = applyReactionOp(once, '👍', 'remove')!;
        expect(gone).toEqual([]);
        expect(applyReactionOp(gone, '👍', 'remove')).toEqual([]);
    });

    it("marks Alma's reaction as hers and never takes back the user's (alma react, X: @Xezn_w)", () => {
        const mine = applyReactionOp([{ emoji: '👍', reactedAt: T }], '🎉', 'add', T, 'assistant')!;
        expect(mine).toEqual([
            { emoji: '👍', reactedAt: T },
            { emoji: '🎉', reactedAt: T, by: 'assistant' },
        ]);
        expect(applyReactionOp(mine, '👍', 'remove', T, 'assistant')).toEqual(mine);
        expect(applyReactionOp(mine, '🎉', 'remove', T, 'assistant')).toEqual([{ emoji: '👍', reactedAt: T }]);
    });

    it('keeps the other reactions when one is removed', () => {
        const list = [
            { emoji: '👍', reactedAt: T },
            { emoji: '❤️', reactedAt: T },
        ];
        expect(applyReactionOp(list, '👍', 'remove')).toEqual([{ emoji: '❤️', reactedAt: T }]);
    });

    it('refuses an add past the cap but still allows removes', () => {
        const full = Array.from({ length: MAX_REACTIONS_PER_MESSAGE }, (_, i) => ({ emoji: String.fromCodePoint(0x1f600 + i), reactedAt: T }));
        expect(applyReactionOp(full, '🔥', 'add')).toBeNull();
        expect(applyReactionOp(full, '😀', 'remove')).toHaveLength(MAX_REACTIONS_PER_MESSAGE - 1);
    });
});

describe('normalizeReactions', () => {
    it('drops garbage and duplicates from stored metadata', () => {
        expect(normalizeReactions('nope')).toEqual([]);
        expect(normalizeReactions([{ emoji: '👍', reactedAt: T }, { emoji: '👍', reactedAt: 'x' }, { emoji: 'hi' }, null, { emoji: '🔥' }])).toEqual([
            { emoji: '👍', reactedAt: T },
            { emoji: '🔥', reactedAt: '' },
        ]);
    });
});

describe('ackReactions', () => {
    it("marks an unreacted message as Alma's", () => {
        expect(ackReactions(undefined, '👀', T)).toEqual([{ emoji: '👀', reactedAt: T, by: 'assistant' }]);
        expect(ackReactions([], '👀', T)).toEqual([{ emoji: '👀', reactedAt: T, by: 'assistant' }]);
    });
    it('never touches a message that already carries a reaction', () => {
        expect(ackReactions([{ emoji: '🔥', reactedAt: T }], '👀', T)).toBeNull();
        expect(ackReactions([{ emoji: '👀', reactedAt: T }], '👀', T)).toBeNull();
        expect(ackReactions([{ emoji: '👀', reactedAt: T, by: 'assistant' }], '👀', T)).toBeNull();
    });
    it('writes nothing for an invalid emoji', () => {
        expect(ackReactions([], '', T)).toBeNull();
        expect(ackReactions([], 'ok', T)).toBeNull();
    });
    it('keeps the author through normalization', () => {
        expect(
            normalizeReactions([
                { emoji: '👀', reactedAt: T, by: 'assistant' },
                { emoji: '👍', reactedAt: T, by: 'x' },
            ])
        ).toEqual([
            { emoji: '👀', reactedAt: T, by: 'assistant' },
            { emoji: '👍', reactedAt: T },
        ]);
    });
});
