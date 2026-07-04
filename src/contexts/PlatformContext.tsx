import { ReactNode, useState, useEffect, useMemo } from 'react';
import { PlatformContext, Platform } from './platformContextDef';

export function PlatformProvider({ children }: { children: ReactNode }) {
    // Default to 'darwin' to avoid Windows-style flicker on macOS
    // This is a better default since the flash is less noticeable on Windows/Linux
    const [platform, setPlatform] = useState<Platform>('darwin');
    const [isLoading, setIsLoading] = useState(true);

    useEffect(() => {
        if (window.platform) {
            window.platform.get().then(p => {
                setPlatform(p as Platform);
                setIsLoading(false);
            });
        } else {
            setIsLoading(false);
        }
    }, []);

    useEffect(() => {
        document.body.dataset.platform = platform;
    }, [platform]);

    const value = useMemo(
        () => ({
            platform,
            isMac: platform === 'darwin',
            isWindows: platform === 'win32',
            isLinux: platform === 'linux',
            isIOS: platform === 'ios',
            isLoading,
        }),
        [platform, isLoading]
    );

    return <PlatformContext.Provider value={value}>{children}</PlatformContext.Provider>;
}
