export const COLLAPSED_CHROME_LEFT_RESERVE_PX = 74;

interface ResolveChromeActionsLeftOptions {
    isIOS: boolean;
    isMac: boolean;
    isRetroTheme: boolean;
    sidebarCollapsed: boolean;
    sidebarWidth: number;
}

/**
 * Keep the floating sidebar actions clear of platform title-bar furniture.
 * Retro Windows themes pin the app icon + "Alma" at the window's left edge,
 * so their collapsed action cluster needs the same reserve as macOS chrome.
 */
export function resolveChromeActionsLeft({ isIOS, isMac, isRetroTheme, sidebarCollapsed, sidebarWidth }: ResolveChromeActionsLeftOptions): number {
    if (isIOS) return 0;
    if (!sidebarCollapsed) return sidebarWidth - 86;
    return isMac || isRetroTheme ? COLLAPSED_CHROME_LEFT_RESERVE_PX : 0;
}
