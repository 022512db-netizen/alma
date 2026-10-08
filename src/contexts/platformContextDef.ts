import { createContext } from 'react';

export type Platform = 'darwin' | 'win32' | 'linux' | 'ios' | 'connected';

export interface PlatformContextValue {
    platform: Platform;
    isMac: boolean;
    isWindows: boolean;
    isLinux: boolean;
    isIOS: boolean;
    isLoading: boolean;
    /** Windows/Linux min/max/close cluster is hidden (Linux tiling compositors). */
    windowControlsHidden: boolean;
}

export const PlatformContext = createContext<PlatformContextValue | null>(null);
