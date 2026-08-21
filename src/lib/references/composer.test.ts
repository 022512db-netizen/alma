import { describe, it, expect } from 'vitest';
import { findReferenceTriggerRun, insertReferenceShorthand } from './composer';

describe('findReferenceTriggerRun', () => {
    it('matches a plain run and reports the run start (at the @)', () => {
        expect(findReferenceTriggerRun('see @Cla')).toEqual({ start: 4, query: 'Cla' });
        expect(findReferenceTriggerRun('@x')).toEqual({ start: 0, query: 'x' });
    });

    it('triggers after CJK text and CJK punctuation', () => {
        expect(findReferenceTriggerRun('研究：@核查')?.query).toBe('核查');
        expect(findReferenceTriggerRun('写回@Mich')?.query).toBe('Mich');
    });

    it('never triggers inside words or emails', () => {
        expect(findReferenceTriggerRun('me@example')).toBeNull();
        expect(findReferenceTriggerRun('foo@')).toBeNull();
    });

    it('rejects materialised tokens being typed', () => {
        expect(findReferenceTriggerRun('@[label](alma:', { allowSpaces: true })).toBeNull();
    });

    it('without allowSpaces a space ends the run (picker closed stays closed)', () => {
        expect(findReferenceTriggerRun('@Claude Code')).toBeNull();
    });

    it('with allowSpaces (picker open) the query spans words', () => {
        expect(findReferenceTriggerRun('@Claude Code 实战', { allowSpaces: true })).toEqual({ start: 0, query: 'Claude Code 实战' });
        expect(findReferenceTriggerRun('see @Claude Code', { allowSpaces: true })?.query).toBe('Claude Code');
    });

    it('with allowSpaces still ends on double space, newline, or space right after @', () => {
        expect(findReferenceTriggerRun('@Claude  next', { allowSpaces: true })).toBeNull();
        expect(findReferenceTriggerRun('@Claude\nCode', { allowSpaces: true })).toBeNull();
        expect(findReferenceTriggerRun('hello @ world', { allowSpaces: true })).toBeNull();
    });

    it('with allowSpaces caps the query length', () => {
        expect(findReferenceTriggerRun(`@${'a '.repeat(40)}`, { allowSpaces: true })).toBeNull();
    });
});

describe('insertReferenceShorthand trigger replacement', () => {
    it('replaces a multi-word run with the badge', () => {
        const text = 'see @Claude Code';
        const { text: next } = insertReferenceShorthand(text, text.length, 'Claude Code 实战教程');
        expect(next).toBe('see @Claude Code 实战教程 ');
    });

    it('replaces a run after CJK punctuation (old regex required whitespace and left the query behind)', () => {
        const text = '研究：@核查';
        const { text: next } = insertReferenceShorthand(text, text.length, '核查清单');
        // The badge needs a whitespace boundary, so one space is inserted —
        // the point is the raw "@核查" run is REPLACED, not left in place.
        expect(next).toBe('研究： @核查清单 ');
        expect(next).not.toContain('@核查 ');
    });
});
