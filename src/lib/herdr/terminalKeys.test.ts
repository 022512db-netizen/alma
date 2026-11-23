// A pane's screen as a terminal: what each key press sends.

import { describe, expect, it } from 'vitest';
import { mouseFrom, mouseInput, pageKeyScrollsView, pastedText, terminalInput, wheelGoesToApp, wheelInput } from './terminalKeys';

const press = (key: string, code = '', mods: Partial<Record<'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey', boolean>> = {}) =>
    terminalInput({ key, code, metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, ...mods });

describe('terminalInput', () => {
    it('leaves plain typing to the input', () => {
        expect(press('a', 'KeyA')).toBeNull();
        expect(press('A', 'KeyA', { shiftKey: true })).toBeNull();
        expect(press(' ', 'Space')).toBeNull();
    });

    it('names the keys herdr knows, with their modifiers', () => {
        expect(press('Enter')).toEqual({ keys: ['enter'] });
        expect(press('Enter', 'Enter', { shiftKey: true })).toEqual({ keys: ['shift+enter'] });
        expect(press('Tab', 'Tab', { shiftKey: true })).toEqual({ keys: ['shift+tab'] });
        expect(press('Escape')).toEqual({ keys: ['esc'] });
        expect(press('ArrowUp')).toEqual({ keys: ['up'] });
        expect(press('ArrowLeft', 'ArrowLeft', { altKey: true })).toEqual({ keys: ['alt+left'] });
        expect(press('Backspace', 'Backspace', { altKey: true })).toEqual({ keys: ['alt+backspace'] });
        expect(press('F5')).toEqual({ keys: ['f5'] });
    });

    it('sends ⌃ and ⌥ letters by their key, whatever character the layout makes', () => {
        expect(press('c', 'KeyC', { ctrlKey: true })).toEqual({ keys: ['ctrl+c'] });
        expect(press('∫', 'KeyB', { altKey: true })).toEqual({ keys: ['alt+b'] });
        expect(press('Ï', 'KeyF', { altKey: true, shiftKey: true })).toEqual({ keys: ['alt+shift+f'] });
        expect(press(' ', 'Space', { ctrlKey: true })).toEqual({ keys: ['ctrl+space'] });
    });

    it('spells out the keys herdr has no name for as xterm does', () => {
        expect(press('Home')).toEqual({ text: '\x1b[H' });
        expect(press('End')).toEqual({ text: '\x1b[F' });
        expect(press('PageUp')).toEqual({ text: '\x1b[5~' });
        expect(press('Delete')).toEqual({ text: '\x1b[3~' });
        expect(press('PageDown', 'PageDown', { shiftKey: true })).toEqual({ text: '\x1b[6;2~' });
        expect(press('End', 'End', { ctrlKey: true })).toEqual({ text: '\x1b[1;5F' });
    });

    it('keeps ⌘ for the app, but for a Mac terminal’s line moves', () => {
        expect(press('c', 'KeyC', { metaKey: true })).toBeNull();
        expect(press('v', 'KeyV', { metaKey: true })).toBeNull();
        expect(press('ArrowLeft', 'ArrowLeft', { metaKey: true })).toEqual({ keys: ['ctrl+a'] });
        expect(press('ArrowRight', 'ArrowRight', { metaKey: true })).toEqual({ keys: ['ctrl+e'] });
        expect(press('Backspace', 'Backspace', { metaKey: true })).toEqual({ keys: ['ctrl+u'] });
    });
});

describe('pastedText', () => {
    it('pastes one line as it is', () => {
        expect(pastedText('ls -la')).toBe('ls -la');
    });

    it('brackets more than one line, with Returns for line breaks', () => {
        expect(pastedText('a\nb\r\nc')).toBe('\x1b[200~a\rb\rc\x1b[201~');
    });
});

describe('the wheel on a full-screen Claude Code (Discord: ferock)', () => {
    it('goes to Claude Code when herdr keeps no lines above its screen', () => {
        expect(wheelGoesToApp({ agent: 'claude', scrollback: 0 })).toBe(true);
        expect(wheelGoesToApp({ agent: 'claude', scrollback: 120 })).toBe(false);
        expect(wheelGoesToApp({ agent: 'claude' })).toBe(false);
        expect(wheelGoesToApp({ agent: null, scrollback: 0 })).toBe(false);
        expect(wheelGoesToApp({ agent: 'codex', scrollback: 0 })).toBe(false);
    });

    it('goes to pi and omp full-screen views too, which scroll themselves', () => {
        expect(wheelGoesToApp({ agent: 'pi', scrollback: 0 })).toBe(true);
        expect(wheelGoesToApp({ agent: 'omp', scrollback: 0 })).toBe(true);
        expect(wheelGoesToApp({ agent: 'pi', scrollback: 40 })).toBe(false);
        expect(wheelGoesToApp({ agent: 'omp', scrollback: 40 })).toBe(false);
    });

    it('is sent as SGR mouse wheel notches, a few at most per event', () => {
        expect(wheelInput(-2)).toBe('\x1b[<64;1;1M\x1b[<64;1;1M');
        expect(wheelInput(1)).toBe('\x1b[<65;1;1M');
        expect(wheelInput(0)).toBe('');
        expect(wheelInput(50).length).toBe(10 * '\x1b[<65;1;1M'.length);
    });
});

describe('pageKeyScrollsView', () => {
    const key = (k: string, mods: Partial<Record<'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey', boolean>> = {}) => ({
        key: k,
        metaKey: false,
        ctrlKey: false,
        altKey: false,
        shiftKey: false,
        ...mods,
    });
    const shell = { scrollback: 1200 };
    const fullScreen = { scrollback: 0 };
    const unknown = { scrollback: null };

    it('pages the view on Shift+PageUp/Down, whatever the app', () => {
        for (const pane of [shell, fullScreen, unknown]) {
            expect(pageKeyScrollsView(key('PageUp', { shiftKey: true }), pane, false)).toBe('up');
            expect(pageKeyScrollsView(key('PageDown', { shiftKey: true }), pane, false)).toBe('down');
        }
    });

    it('pages the view on plain PageUp/Down when herdr keeps history (a shell, pi, omp)', () => {
        expect(pageKeyScrollsView(key('PageUp'), shell, false)).toBe('up');
        expect(pageKeyScrollsView(key('PageDown'), shell, false)).toBe('down');
    });

    it('leaves plain PageUp/Down to a full-screen app, or when herdr does not say', () => {
        expect(pageKeyScrollsView(key('PageUp'), fullScreen, false)).toBeNull();
        expect(pageKeyScrollsView(key('PageDown'), unknown, false)).toBeNull();
        // ...which then gets xterm's bytes.
        expect(terminalInput({ ...key('PageUp'), code: 'PageUp' })).toEqual({ text: '\x1b[5~' });
    });

    it('keeps paging the view once it is scrolled back', () => {
        expect(pageKeyScrollsView(key('PageDown'), fullScreen, true)).toBe('down');
        expect(pageKeyScrollsView(key('PageUp'), unknown, true)).toBe('up');
    });

    it('leaves modified page keys and other keys alone', () => {
        expect(pageKeyScrollsView(key('PageUp', { ctrlKey: true }), shell, true)).toBeNull();
        expect(pageKeyScrollsView(key('PageDown', { altKey: true, shiftKey: true }), shell, false)).toBeNull();
        expect(pageKeyScrollsView(key('PageUp', { metaKey: true }), shell, false)).toBeNull();
        expect(pageKeyScrollsView(key('ArrowUp', { shiftKey: true }), shell, true)).toBeNull();
    });
});

describe('mouse reports to an app that asked for them', () => {
    const sgr = { tracking: 'drag', sgr: true } as const;
    it('a click is a press and a release at the cell, in SGR', () => {
        expect(mouseInput(sgr, 'press', 0, 12, 3)).toBe('\x1b[<0;12;3M');
        expect(mouseInput(sgr, 'release', 0, 12, 3)).toBe('\x1b[<0;12;3m');
        expect(mouseInput(sgr, 'press', 2, 1, 1, { ctrl: true })).toBe('\x1b[<18;1;1M');
    });
    it('a drag is motion with the button held (gitpane moves its divider so)', () => {
        expect(mouseInput(sgr, 'move', 0, 40, 5)).toBe('\x1b[<32;40;5M');
        expect(mouseInput(sgr, 'move', null, 40, 5)).toBe('');
        expect(mouseInput({ tracking: 'press', sgr: true }, 'move', 0, 40, 5)).toBe('');
        expect(mouseInput({ tracking: 'any', sgr: true }, 'move', null, 40, 5)).toBe('\x1b[<35;40;5M');
    });
    it("without 1006 it is xterm's legacy bytes, released as button 3", () => {
        const legacy = { tracking: 'press', sgr: false } as const;
        expect(mouseInput(legacy, 'press', 0, 1, 1)).toBe('\x1b[M !!');
        expect(mouseInput(legacy, 'release', 0, 1, 1)).toBe('\x1b[M#!!');
        expect(mouseInput(legacy, 'press', 0, 300, 1)).toBe('');
    });
    it('reads what the pane says, and nothing else', () => {
        expect(mouseFrom({ tracking: 'drag', sgr: true })).toEqual({ tracking: 'drag', sgr: true });
        expect(mouseFrom({ tracking: 'nope' })).toBeNull();
        expect(mouseFrom(undefined)).toBeNull();
    });
});
