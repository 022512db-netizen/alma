import { ReactNode, useState, useCallback, useEffect } from 'react';
import { useSettings } from '@/hooks';
import { SidebarContext } from './sidebarContextDef';
import { LAYOUT_DEFAULT_WIDTHS, onLayoutReset } from '@/lib/layoutReset';

export function SidebarProvider({ children }: { children: ReactNode }) {
    const { settings, updateSettings } = useSettings();
    // On phones the sidebar overlays the (narrow) content, so start collapsed —
    // a 280px rail would otherwise crowd out the chat on a ~390px screen.
    const isPhone = typeof document !== 'undefined' && document.body.dataset.platform === 'ios';
    const [collapsed, setCollapsed] = useState(isPhone);
    const [width, setWidthState] = useState<number>(settings?.ui?.sidebarWidth || LAYOUT_DEFAULT_WIDTHS.sidebar);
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

    // Divider double-click: back to the default width, persisted right away
    // (the resize-end save below reads `width` from a closure and would still
    // see the dragged value).
    const resetWidth = useCallback(() => {
        setWidthState(LAYOUT_DEFAULT_WIDTHS.sidebar);
        if (settings && settings.ui.sidebarWidth !== LAYOUT_DEFAULT_WIDTHS.sidebar) {
            updateSettings({ ui: { ...settings.ui, sidebarWidth: LAYOUT_DEFAULT_WIDTHS.sidebar } });
        }
    }, [settings, updateSettings]);

    // A whole-layout reset persists both widths in ONE settings write (see
    // lib/layoutReset.ts); here only the live width has to follow.
    useEffect(() => onLayoutReset(() => setWidthState(LAYOUT_DEFAULT_WIDTHS.sidebar)), []);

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
                resetWidth,
            }}
        >
            {children}
        </SidebarContext.Provider>
    );
}
