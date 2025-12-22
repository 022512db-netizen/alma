import { memo } from 'react';
import { Sidebar } from '@/components/Sidebar';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { useReveal } from '@/contexts/useRevealContext';
import { cn } from '@/lib/utils';
import { SnowAccumulation } from '@/components/ChristmasEffects';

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
            {/* Christmas snow accumulation - positioned at top of sidebar */}
            {!collapsed && (
                <div
                    className="absolute left-[10px] z-20 pointer-events-none h-[14px]"
                    style={{
                        top: 'calc(0.625rem - 14px)', // m-2.5 (10px) - snow height, so snow sits on top edge
                        right: 0,
                    }}
                >
                    <SnowAccumulation variant="piling" />
                </div>
            )}
        </div>
    );
});
