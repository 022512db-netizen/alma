import { memo, useEffect } from 'react';
import { createPortal } from 'react-dom';
import { Sidebar } from '@/components/Sidebar';
import { GTDSidebar } from '@/components/GTDSidebar';
import { ProjectSidebar } from '@/components/ProjectSidebar';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { useReveal } from '@/contexts/useRevealContext';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { useSettings } from '@/hooks';
import { cn } from '@/lib/utils';
import { SnowAccumulation } from '@/components/ChristmasEffects';
import { UI_FONT_SIZE_DEFAULT } from '@/lib/ui-appearance-defaults';

// Prewarm the More-menu popover BrowserWindow during true renderer idle, so the
// first hover doesn't pay the BrowserWindow + React boot cost. Fires once per
// main-window session.
let moreMenuPrewarmed = false;
function prewarmMoreMenuOnIdle() {
    if (moreMenuPrewarmed) return;
    moreMenuPrewarmed = true;
    const fire = () => {
        window.moreMenu?.prewarm?.().catch(() => {
            /* best-effort */
        });
    };
    type IdleWindow = Window & {
        requestIdleCallback?: (cb: () => void, opts?: { timeout?: number }) => number;
    };
    const w = window as IdleWindow;
    if (typeof w.requestIdleCallback === 'function') {
        w.requestIdleCallback(fire, { timeout: 5000 });
    } else {
        setTimeout(fire, 2000);
    }
}

export const PersistentSidebar = memo(function PersistentSidebar() {
    const { collapsed, toggleCollapsed, width, setWidth, isResizing, setIsResizing } = useSidebarContext();
    const { sidebarVisible, fadeDuration, immediate } = useReveal();
    const { settings } = useSettings();
    // On phones the sidebar is a native-style overlay drawer, not a docked
    // rail: it slides over the content with a dimmed backdrop and never
    // squeezes the chat column. (Read from context at render time — a
    // module-level DOM check races the pre-paint platform assignment.)
    const { isIOS: IS_PHONE, isMac } = usePlatformContext();

    useEffect(() => {
        prewarmMoreMenuOnIdle();
    }, []);

    // Determine which sidebar to render based on settings
    const sidebarMode = settings?.ui?.sidebarMode ?? 'simple';
    const SidebarComponent = sidebarMode === 'gtd' ? GTDSidebar : sidebarMode === 'project' ? ProjectSidebar : Sidebar;

    const drawerWidth = IS_PHONE ? Math.min(320, Math.round((typeof window !== 'undefined' ? window.innerWidth : 375) * 0.85)) : width;

    if (IS_PHONE) {
        // Portal to <body> so the drawer + backdrop escape any transformed
        // ancestor (which would otherwise scope `position: fixed`) and sit
        // above all app content.
        return createPortal(
            <>
                {/* Backdrop — tap to dismiss, like any native drawer */}
                <div
                    className={cn(
                        'fixed inset-0 z-[200] bg-black/40 transition-opacity duration-300',
                        collapsed ? 'pointer-events-none opacity-0' : 'opacity-100'
                    )}
                    onClick={toggleCollapsed}
                />
                <div
                    data-ios-drawer
                    className="fixed left-0 top-0 z-[201] h-full overflow-hidden bg-background dark:bg-sidebar"
                    style={{
                        paddingTop: 'env(safe-area-inset-top)',
                        width: drawerWidth,
                        // The Sidebar card carries its own margins so it's a hair
                        // wider than this container; overflow-hidden clips it and
                        // the extra px keeps any sub-pixel seam off-screen.
                        transform: collapsed ? 'translateX(calc(-100% - 4px))' : 'translateX(0)',
                        transition: 'transform 340ms cubic-bezier(0.32, 0.72, 0, 1)',
                        willChange: 'transform',
                        pointerEvents: collapsed ? 'none' : 'auto',
                        boxShadow: collapsed ? 'none' : '4px 0 28px rgba(0,0,0,0.28)',
                    }}
                >
                    <SidebarComponent
                        collapsed={false}
                        onToggle={toggleCollapsed}
                        width={drawerWidth}
                        onWidthChange={setWidth}
                        onResizingChange={setIsResizing}
                        minWidth={drawerWidth}
                        maxWidth={drawerWidth}
                    />
                </div>
            </>,
            document.body
        );
    }

    return (
        <div
            className={cn(
                // persistent-sidebar-layer: themed hook — the win98 theme swaps
                // the inline rounded clip below for a square one (win98.css)
                'persistent-sidebar-layer absolute left-0 top-0 h-screen z-10 ease-out',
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
                // This layer sits outside Layout's rounded overflow-hidden shell, and
                // the macOS window surface is rectangular — so the card's drop shadow
                // paints past the window's rounded silhouette and shows over the
                // desktop as a dark spur at the bottom-left corner. Clip the left
                // corners to the window radius (26px, must match Layout's
                // rounded-[26px]); the negative right inset leaves room for the
                // card's overhang, its shadow, and the snow overlay.
                clipPath: isMac ? 'inset(0 -60px 0 0 round 26px 0 0 26px)' : undefined,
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
                    <SnowAccumulation
                        variant="piling-rounded"
                        // Track the sidebar card's rounded-[calc(26px_-_0.625rem)]
                        // corner (26px window radius − m-2.5 gutter in px).
                        borderRadius={26 - 0.625 * (settings?.ui?.fontSize ?? UI_FONT_SIZE_DEFAULT)}
                        heightScale={0.55}
                        showSparkles={false}
                    />
                </div>
            )}
        </div>
    );
});
