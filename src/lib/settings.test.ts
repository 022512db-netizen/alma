import { describe, expect, it } from 'vitest';
import { getPlatformDefaultKeybindings, isMacKeyboard, keybindingsForKeyboard } from './settings';

const MAC = { platform: 'MacIntel', userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15' };
const WIN = { platform: 'Win32', userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64)' };

describe('isMacKeyboard', () => {
    it('is the Mac app, or a remote computer window opened on a Mac', () => {
        expect(isMacKeyboard('darwin', WIN)).toBe(true);
        expect(isMacKeyboard('connected', MAC)).toBe(true);
        expect(isMacKeyboard('connected', WIN)).toBe(false);
        expect(isMacKeyboard('win32', MAC)).toBe(false);
        expect(isMacKeyboard('ios', MAC)).toBe(false);
    });
});

describe('keybindingsForKeyboard', () => {
    // The host's settings with nothing saved: the renderer's Ctrl+ defaults.
    const hostDefaults = getPlatformDefaultKeybindings('linux');

    it('presses a host Ctrl+ binding with ⌘ in a remote computer window on a Mac (Discord: jym)', () => {
        const kb = keybindingsForKeyboard(hostDefaults, 'connected', isMacKeyboard('connected', MAC));
        expect(kb.newChatThread).toBe('Cmd+N');
        expect(kb.searchThreads).toBe('Cmd+F');
        expect(kb.openSettings).toBe('Cmd+,');
        expect(kb.toggleSidebar).toBe('Cmd+B');
        expect(kb.goBack).toBe('Cmd+[');
        // Ctrl+Tab is Ctrl+Tab on a Mac too; Enter has no modifier.
        expect(kb.nextThread).toBe('Ctrl+Tab');
        expect(kb.sendMessage).toBe('Enter');
        // The host's settings object is left as it was.
        expect(hostDefaults.newChatThread).toBe('Ctrl+N');
    });

    it('presses a Mac host ⌘ binding with Ctrl in a remote computer window off a Mac', () => {
        const kb = keybindingsForKeyboard(getPlatformDefaultKeybindings('darwin'), 'connected', false);
        expect(kb.newChatThread).toBe('Ctrl+N');
        expect(kb.goForward).toBe('Ctrl+]');
    });

    it('leaves Windows and Linux bindings alone', () => {
        const kb = keybindingsForKeyboard({ ...hostDefaults, newChatThread: 'Cmd+N' }, 'win32', false);
        expect(kb.newChatThread).toBe('Cmd+N');
        expect(keybindingsForKeyboard(hostDefaults, 'linux', false)).toEqual(hostDefaults);
    });
});
