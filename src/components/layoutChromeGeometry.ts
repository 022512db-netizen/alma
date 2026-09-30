export const COLLAPSED_CHROME_LEFT_RESERVE_PX = 74;

/**
 * The expanded cluster (three h-7 buttons + two gap-1 gaps) is rem-sized, so it
 * grows with the user's UI font size while the sidebar width is in px. Anchor it
 * by its right edge instead: compose's right edge sits 3.25px inside the sidebar
 * width (the 13px-root geometry), and the cluster's 5.75rem extends leftward.
 * 8px is the container's left padding.
 */
const EXPANDED_CLUSTER_WIDTH_REM = 5.75;
const EXPANDED_RIGHT_INSET_PX = 3.25 + 8;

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
export function resolveChromeActionsLeft({ isIOS, isMac, isRetroTheme, sidebarCollapsed, sidebarWidth }: ResolveChromeActionsLeftOptions): string {
    if (isIOS) return '0px';
    const reserve = isMac || isRetroTheme ? COLLAPSED_CHROME_LEFT_RESERVE_PX : 0;
    if (!sidebarCollapsed) return `max(${reserve}px, calc(${sidebarWidth - EXPANDED_RIGHT_INSET_PX}px - ${EXPANDED_CLUSTER_WIDTH_REM}rem))`;
    return `${reserve}px`;
}
