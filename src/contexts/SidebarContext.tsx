import { ReactNode, useState, useCallback, useEffect } from 'react';
import { useSettings } from '@/hooks';
import { SidebarContext } from './sidebarContextDef';

export function SidebarProvider({ children }: { children: ReactNode }) {
    const { settings, updateSettings } = useSettings();
    const [collapsed, setCollapsed] = useState(false);
    const [width, setWidthState] = useState<number>(settings?.ui?.sidebarWidth || 280);
    const [isResizing, setIsResizing] = useState(false);

    // Sync width from settings
    useEffect(() => {
        if (settings?.ui?.sidebarWidth) {
            setWidthState(settings.ui.sidebarWidth);
        }
    }, [settings?.ui?.sidebarWidth]);

    const toggleCollapsed = useCallback(() => {
        setCollapsed(prev => !prev);
    }, []);

    const setWidth = useCallback((newWidth: number) => {
        setWidthState(newWidth);
    }, []);

    const handleSetIsResizing = useCallback(
        (resizing: boolean) => {
            setIsResizing(resizing);
            // Save width to settings when resizing ends
            if (!resizing && settings && width !== settings.ui.sidebarWidth) {
                updateSettings({
                    ui: {
                        ...settings.ui,
                        sidebarWidth: width,
                    },
                });
            }
        },
        [settings, width, updateSettings]
    );

    return (
        <SidebarContext.Provider
            value={{
                collapsed,
                setCollapsed,
                toggleCollapsed,
                width,
                setWidth,
                isResizing,
                setIsResizing: handleSetIsResizing,
            }}
        >
            {children}
        </SidebarContext.Provider>
    );
}
