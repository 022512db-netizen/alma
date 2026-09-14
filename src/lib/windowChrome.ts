import type { Platform } from '@/contexts/platformContextDef';

export type SettingsWindowControlMode = 'native' | 'standard-dom' | 'retro-dom' | 'none';

/**
 * The Settings BrowserWindow keeps the Windows system caption buttons. Drawing
 * another DOM strip there creates two minimize/maximize/close groups. macOS's
 * transparent Settings window and Linux's hidden title bar still need Alma's
 * DOM controls.
 */
export function resolveSettingsWindowControlMode(platform: Platform, isRetroTheme: boolean): SettingsWindowControlMode {
    if (platform === 'connected') return 'native';
    if (platform === 'ios') return 'none';
    if (platform === 'win32') return 'native';
    return isRetroTheme ? 'retro-dom' : 'standard-dom';
}

export interface ThreadTitleBarPresentation {
    metaAlign: 'center' | 'left';
    portalMeta: boolean;
    showCollapsedThreadTitle: boolean;
}

/**
 * Retro themes have a single 26-29px system title band. It cannot hold a
 * thread title plus a second metadata row; keep the app title at the leading
 * edge and place one metadata line in the centre of the window instead.
 */
export function resolveThreadTitleBarPresentation(platform: Platform, isRetroTheme: boolean): ThreadTitleBarPresentation {
    if (isRetroTheme) {
        return { metaAlign: 'center', portalMeta: true, showCollapsedThreadTitle: false };
    }
    return {
        metaAlign: platform === 'darwin' ? 'center' : 'left',
        portalMeta: false,
        showCollapsedThreadTitle: true,
    };
}

// Layout's standard DOM window controls: three 2rem buttons and a .5rem
// right inset. Keep reservations density-scaled and identical in every dock.
export function windowChromeRightPadding(platform: Platform, isWin98Theme: boolean): string | undefined {
    return (platform === 'win32' || platform === 'linux') && !isWin98Theme ? '6.5rem' : undefined;
}
