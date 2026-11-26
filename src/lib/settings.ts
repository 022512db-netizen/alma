import { AppSettings } from '@/types';

// Utility function to get platform-aware default keybindings
export const getPlatformDefaultKeybindings = (platform?: string): AppSettings['keybindings'] => {
    const isMac = platform === 'darwin';
    return {
        newChatThread: isMac ? 'Cmd+N' : 'Ctrl+N',
        quickChat: isMac ? 'Cmd+Shift+Space' : 'Ctrl+Shift+Space',
        searchThreads: isMac ? 'Cmd+F' : 'Ctrl+F',
        sendMessage: 'Enter',
        openSettings: isMac ? 'Cmd+,' : 'Ctrl+,',
        toggleSidebar: isMac ? 'Cmd+B' : 'Ctrl+B',
        toggleWhisper: isMac ? 'Cmd+Shift+V' : 'Ctrl+Shift+V',
        nextThread: 'Ctrl+Tab',
        previousThread: 'Ctrl+Shift+Tab',
        goBack: isMac ? 'Cmd+[' : 'Ctrl+[',
        goForward: isMac ? 'Cmd+]' : 'Ctrl+]',
    };
};

type KeyboardNavigator = Pick<Navigator, 'platform' | 'userAgent'>;

/**
 * Whether the keyboard being typed on is a Mac's: the app on macOS, or a
 * remote computer's window (platform 'connected') opened on a Mac. That
 * window reports 'connected', not 'darwin', so isMac is false there and its
 * shortcuts took Ctrl where a Mac presses ⌘ (Discord: jym).
 */
export const isMacKeyboard = (platform?: string, nav: KeyboardNavigator | undefined = typeof navigator === 'undefined' ? undefined : navigator): boolean => {
    if (platform === 'darwin') return true;
    if (platform !== 'connected' || !nav) return false;
    return /mac/i.test(nav.platform || '') || /Macintosh/.test(nav.userAgent || '');
};

/**
 * settings.keybindings as this keyboard presses them. The settings belong to
 * the computer that stores them: a remote computer's window reads its host's,
 * which hold the Ctrl+ defaults when nothing was saved (or ⌘ when the host is
 * a Mac). On a Mac keyboard a Ctrl+ binding whose macOS default is ⌘ reads as
 * ⌘ (as Layout migrates it on macOS); in a remote computer's window off a
 * Mac, a ⌘ binding reads as Ctrl. The host's settings are never rewritten.
 */
export const keybindingsForKeyboard = (
    keybindings: AppSettings['keybindings'],
    platform?: string,
    mac: boolean = isMacKeyboard(platform)
): AppSettings['keybindings'] => {
    if (platform !== 'darwin' && platform !== 'connected') return keybindings;
    const macDefaults = getPlatformDefaultKeybindings('darwin');
    const out = { ...keybindings };
    for (const key of Object.keys(macDefaults) as Array<keyof typeof macDefaults>) {
        const value = keybindings[key];
        if (!value) continue;
        if (mac && value.startsWith('Ctrl+') && macDefaults[key]?.startsWith('Cmd+')) {
            out[key] = 'Cmd+' + value.slice('Ctrl+'.length);
        } else if (!mac && platform === 'connected' && value.startsWith('Cmd+')) {
            out[key] = 'Ctrl+' + value.slice('Cmd+'.length);
        }
    }
    return out;
};
