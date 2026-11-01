// A pane's screen as a terminal: what each key press sends.

import { describe, expect, it } from 'vitest';
import { pastedText, terminalInput, wheelGoesToApp, wheelInput } from './terminalKeys';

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
        expect(wheelGoesToApp({ agent: 'pi', scrollback: 0 })).toBe(false);
    });

    it('is sent as SGR mouse wheel notches, a few at most per event', () => {
        expect(wheelInput(-2)).toBe('\x1b[<64;1;1M\x1b[<64;1;1M');
        expect(wheelInput(1)).toBe('\x1b[<65;1;1M');
        expect(wheelInput(0)).toBe('');
        expect(wheelInput(50).length).toBe(10 * '\x1b[<65;1;1M'.length);
    });
});
