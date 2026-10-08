import type { Platform } from '@/contexts/platformContextDef';

export type SettingsWindowControlMode = 'native' | 'standard-dom' | 'retro-dom' | 'none';

/**
 * Every desktop Settings window draws Alma's own controls. The window is
 * `titleBarStyle: 'hidden'` on all three platforms, and on Windows/Linux that
 * means NO system caption buttons at all (Electron only shows them with
 * `titleBarOverlay`) — treating win32 as "native" once shipped a settings
 * window with nothing to close it by (Windows user screenshot). Only the
 * temporary handoff window keeps a real native frame.
 */
export function resolveSettingsWindowControlMode(platform: Platform, isRetroTheme: boolean): SettingsWindowControlMode {
    if (platform === 'connected') return 'native';
    if (platform === 'ios') return 'none';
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
// Nothing to reserve when the cluster is hidden (Linux tiling compositors).
export function windowChromeRightPadding(platform: Platform, isWin98Theme: boolean, controlsHidden = false): string | undefined {
    return (platform === 'win32' || platform === 'linux') && !isWin98Theme && !controlsHidden ? '6.5rem' : undefined;
}
