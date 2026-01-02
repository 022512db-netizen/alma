import { createContext } from 'react';

export type Platform = 'darwin' | 'win32' | 'linux';

export interface PlatformContextValue {
    platform: Platform;
    isMac: boolean;
    isWindows: boolean;
    isLinux: boolean;
    isLoading: boolean;
}

export const PlatformContext = createContext<PlatformContextValue | null>(null);
