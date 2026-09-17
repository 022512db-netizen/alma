import { describe, it, expect } from 'vitest';
import { reconcileMentionTabs, resolveActiveMention, tabsAfterSend } from './mentionInspector';
import type { ComposerReferenceToken } from '@/lib/references/core';

const tok = (id: string, kind = 'file'): ComposerReferenceToken => ({ label: id, uri: `alma://${kind}/${id}`, kind }) as ComposerReferenceToken;
const tab = (id: string, pinned = false, attached = true) => ({ token: tok(id), pinned, attached });

describe('reconcileMentionTabs', () => {
    it('opens a tab only for a reference actually attached to the draft', () => {
        expect(reconcileMentionTabs([], [tok('a')]).map(t => t.token.label)).toEqual(['a']);
    });

    it('adds newest last, so the tab strip reads in attachment order', () => {
        const after = reconcileMentionTabs([tab('a')], [tok('a'), tok('b')]);
        expect(after.map(t => t.token.label)).toEqual(['a', 'b']);
    });

    it('closes a tab when its token leaves the draft — a tab must not outlive its attachment', () => {
        expect(reconcileMentionTabs([tab('a'), tab('b')], [tok('b')]).map(t => t.token.label)).toEqual(['b']);
    });

    it('keeps a pinned tab whose token is gone: reading is not referencing', () => {
        expect(reconcileMentionTabs([tab('a', true)], []).map(t => t.token.label)).toEqual(['a']);
    });

    it('never duplicates a tab when the same token is reconciled again', () => {
        const once = reconcileMentionTabs([], [tok('a')]);
        expect(reconcileMentionTabs(once, [tok('a')])).toHaveLength(1);
    });

    it('empties when the draft has nothing attached', () => {
        expect(reconcileMentionTabs([tab('a')], [])).toEqual([]);
    });

    it('marks a pinned tab detached once its token leaves, and attached again when it returns', () => {
        const orphaned = reconcileMentionTabs([tab('a', true)], []);
        expect(orphaned.map(t => t.attached)).toEqual([false]);
        expect(reconcileMentionTabs(orphaned, [tok('a')]).map(t => t.attached)).toEqual([true]);
    });

    it('reopens a tab that was closed while its token stayed in the draft — which is why the strip cannot offer that close', () => {
        // The pinned tab for `a` was removed from the strip; `a` is still in the draft.
        const after = reconcileMentionTabs([], [tok('a'), tok('b')]);
        expect(after.map(t => [t.token.label, t.attached])).toEqual([
            ['a', true],
            ['b', true],
        ]);
    });
});

describe('resolveActiveMention', () => {
    it('shows the newest attachment by default', () => {
        expect(resolveActiveMention([tab('a'), tab('b')], null)).toBe(tok('b').uri);
    });

    it('honours an explicit choice while it exists', () => {
        expect(resolveActiveMention([tab('a'), tab('b')], tok('a').uri)).toBe(tok('a').uri);
    });

    it('falls back when the chosen tab has closed', () => {
        expect(resolveActiveMention([tab('b')], tok('a').uri)).toBe(tok('b').uri);
    });

    it('has nothing to show with no tabs', () => {
        expect(resolveActiveMention([], tok('a').uri)).toBeNull();
    });
    it('returns the same array when nothing changed (it runs per keystroke)', () => {
        const open = [tab('a'), tab('b', true)];
        expect(reconcileMentionTabs(open, [tok('a'), tok('b')])).toBe(open);
        expect(reconcileMentionTabs([], [])).toEqual([]);
    });
});

describe('tabsAfterSend', () => {
    it('lets go of everything that described the draft just sent', () => {
        expect(tabsAfterSend([tab('a'), tab('b')])).toEqual([]);
    });

    it('keeps what the user pinned — and pinning alone attaches nothing to the next turn', () => {
        const kept = tabsAfterSend([tab('a'), tab('b', true)]);
        expect(kept.map(t => t.token.label)).toEqual(['b']);
        expect(kept.every(t => t.pinned)).toBe(true);
        // Nothing holds it any more, so the strip may close it.
        expect(kept.every(t => !t.attached)).toBe(true);
    });
});
