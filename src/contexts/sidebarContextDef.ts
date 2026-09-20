import { createContext } from 'react';

export interface SidebarContextValue {
    collapsed: boolean;
    setCollapsed: (collapsed: boolean) => void;
    toggleCollapsed: () => void;
    width: number;
    setWidth: (width: number) => void;
    isResizing: boolean;
    setIsResizing: (isResizing: boolean) => void;
    /** Put the sidebar back to its default width and persist it (divider double-click). */
    resetWidth: () => void;
}

export const SidebarContext = createContext<SidebarContextValue | null>(null);
