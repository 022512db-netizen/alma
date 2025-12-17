import { memo } from 'react';
import { Sidebar } from '@/components/Sidebar';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { useReveal } from '@/contexts/useRevealContext';
import { cn } from '@/lib/utils';

export const PersistentSidebar = memo(function PersistentSidebar() {
    const { collapsed, toggleCollapsed, width, setWidth, setIsResizing } = useSidebarContext();
    const { sidebarVisible, fadeDuration, immediate } = useReveal();

    return (
        <div
            className={cn('absolute left-0 top-0 h-screen z-10 ease-out', !immediate && 'transition-opacity', sidebarVisible ? 'opacity-100' : 'opacity-0')}
            style={{
                width: collapsed ? 0 : width,
                transitionDuration: immediate ? '0ms' : `${fadeDuration}ms`,
            }}
        >
            <Sidebar
                collapsed={collapsed}
                onToggle={toggleCollapsed}
                width={width}
                onWidthChange={setWidth}
                onResizingChange={setIsResizing}
                minWidth={200}
                maxWidth={500}
            />
        </div>
    );
});
