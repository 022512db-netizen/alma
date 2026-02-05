import { memo } from 'react';
import { Sidebar } from '@/components/Sidebar';
import { GTDSidebar } from '@/components/GTDSidebar';
import { ProjectSidebar } from '@/components/ProjectSidebar';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { useReveal } from '@/contexts/useRevealContext';
import { useSettings } from '@/hooks';
import { cn } from '@/lib/utils';
import { SnowAccumulation } from '@/components/ChristmasEffects';

export const PersistentSidebar = memo(function PersistentSidebar() {
    const { collapsed, toggleCollapsed, width, setWidth, isResizing, setIsResizing } = useSidebarContext();
    const { sidebarVisible, fadeDuration, immediate } = useReveal();
    const { settings } = useSettings();

    // Determine which sidebar to render based on settings
    const sidebarMode = settings?.ui?.sidebarMode ?? 'simple';
    const SidebarComponent = sidebarMode === 'gtd' ? GTDSidebar : sidebarMode === 'project' ? ProjectSidebar : Sidebar;

    return (
        <div
            className={cn(
                'absolute left-0 top-0 h-screen z-10 ease-out',
                !immediate && 'transition-opacity',
                !isResizing && 'transition-all duration-500 ease-in-out',
                sidebarVisible ? 'opacity-100' : 'opacity-0'
            )}
            style={{
                width: collapsed ? 0 : width,
                transitionDuration: immediate ? '0ms' : `${fadeDuration}ms`,
                // Force GPU layer to prevent flicker during main content scroll
                transform: 'translateZ(0)',
                willChange: 'transform',
                backfaceVisibility: 'hidden',
            }}
        >
            <SidebarComponent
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
                    className="absolute z-20 pointer-events-none"
                    style={{
                        top: 'calc(0.625rem - 14px)', // m-2.5 (10px) - snow height, so snow sits on top edge
                        left: 'calc(0.625rem - 2px)',
                        right: -11,
                        height: '42px', // enough for snow + corner drapes
                    }}
                >
                    <SnowAccumulation variant="piling-rounded" borderRadius={18} heightScale={0.55} showSparkles={false} />
                </div>
            )}
        </div>
    );
});
