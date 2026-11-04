import { describe, expect, it, vi } from 'vitest';
import { FOCUS_REQUEST_TTL_MS, focusUnlessTyping, isTextEntry, requestPaneFocus, takePaneFocus } from './paneFocus';

const el = (tagName: string, extra: Record<string, unknown> = {}) =>
    ({ tagName, isContentEditable: false, focus: vi.fn(), ...extra }) as unknown as HTMLElement;

describe('pane focus requests', () => {
    it('is taken once, by the pane it was for', () => {
        requestPaneFocus('a', 1000);
        expect(takePaneFocus('b', 1000)).toBe(false);
        expect(takePaneFocus('a', 1001)).toBe(true);
        expect(takePaneFocus('a', 1002)).toBe(false);
    });

    it('the latest pick wins', () => {
        requestPaneFocus('a', 1000);
        requestPaneFocus('b', 1001);
        expect(takePaneFocus('a', 1002)).toBe(false);
        expect(takePaneFocus('b', 1002)).toBe(true);
    });

    it('a stale ask is dropped', () => {
        requestPaneFocus('a', 1000);
        expect(takePaneFocus('a', 1000 + FOCUS_REQUEST_TTL_MS + 1)).toBe(false);
        expect(takePaneFocus('a', 1000)).toBe(false);
    });

    it('without a pick, a pane opened any other way takes nothing', () => {
        expect(takePaneFocus('z')).toBe(false);
    });
});

describe('isTextEntry', () => {
    it('knows text fields from buttons', () => {
        expect(isTextEntry(null)).toBe(false);
        expect(isTextEntry(el('TEXTAREA'))).toBe(true);
        expect(isTextEntry(el('INPUT', { type: 'text' }))).toBe(true);
        expect(isTextEntry(el('INPUT', { type: 'search' }))).toBe(true);
        expect(isTextEntry(el('INPUT', { type: 'checkbox' }))).toBe(false);
        expect(isTextEntry(el('DIV', { isContentEditable: true }))).toBe(true);
        expect(isTextEntry(el('BUTTON'))).toBe(false);
    });
});

describe('focusUnlessTyping', () => {
    it('moves focus from the sidebar row to the field', () => {
        const target = el('TEXTAREA');
        focusUnlessTyping(target, el('BUTTON'));
        expect(target.focus).toHaveBeenCalledOnce();
    });

    it('leaves another text field alone', () => {
        const target = el('TEXTAREA');
        focusUnlessTyping(target, el('INPUT', { type: 'text' }));
        expect(target.focus).not.toHaveBeenCalled();
    });

    it('does nothing when the field already has focus', () => {
        const target = el('TEXTAREA');
        focusUnlessTyping(target, target);
        expect(target.focus).not.toHaveBeenCalled();
    });
});
