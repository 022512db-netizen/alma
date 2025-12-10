import { useContext } from 'react';
import { SidebarContext } from './sidebarContextDef';

export function useSidebarContext() {
    const context = useContext(SidebarContext);
    if (!context) {
        throw new Error('useSidebarContext must be used within a SidebarProvider');
    }
    return context;
}
