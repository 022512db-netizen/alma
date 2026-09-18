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
