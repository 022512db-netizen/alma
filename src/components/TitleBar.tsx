import { useState, useEffect } from 'react';
import { Minus, X, Maximize2 } from 'lucide-react';
import { cn } from '@/lib/utils';

declare global {
    interface Window {
        windowControls: {
            minimize: () => Promise<void>;
            maximize: () => Promise<boolean>;
            close: () => Promise<void>;
            isMaximized: () => Promise<boolean>;
            isFocused: () => Promise<boolean>;
            onFocusChange: (callback: (focused: boolean) => void) => () => void;
        };
        platform: {
            get: () => Promise<string>;
        };
    }
}

export function TitleBar() {
    const [platform, setPlatform] = useState<'darwin' | 'win32' | 'linux'>('win32');

    useEffect(() => {
        const initializePlatform = async () => {
            if (window.platform) {
                const platformName = await window.platform.get();
                setPlatform(platformName as 'darwin' | 'win32' | 'linux');
            }
        };

        initializePlatform();
    }, []);

    const isMac = platform === 'darwin';

    return (
        <div
            className={cn('flex items-center h-12 select-none relative z-50', isMac ? 'justify-center' : 'justify-between')}
            style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
        >
            {/* macOS style - title centered */}
            {isMac && (
                <div className="flex-1 text-center">
                    <h1 className="text-sm font-medium text-foreground">Alma</h1>
                </div>
            )}

            {/* Windows/Linux style - title on left, controls on right */}
            {!isMac && (
                <>
                    <div className="flex items-center px-4">
                        <h1 className="text-sm font-medium text-foreground">Alma</h1>
                    </div>

                    <div className="flex" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                        <button className="flex items-center justify-center w-12 h-12 hover:bg-muted/60 transition-colors" title="Minimize">
                            <Minus size={16} className="text-muted-foreground hover:text-foreground transition-colors" />
                        </button>

                        <button className="flex items-center justify-center w-12 h-12 hover:bg-muted/60 transition-colors" title="Maximize">
                            <Maximize2 size={14} className="text-muted-foreground hover:text-foreground transition-colors" />
                        </button>

                        <button
                            className="flex items-center justify-center w-12 h-12 hover:bg-destructive/90 hover:text-destructive-foreground transition-colors"
                            title="Close"
                        >
                            <X size={16} />
                        </button>
                    </div>
                </>
            )}
        </div>
    );
}
