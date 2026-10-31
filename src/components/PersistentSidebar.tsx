import { memo, useEffect } from 'react';
import { useLocation } from 'react-router-dom';
import { Sidebar } from '@/components/Sidebar';
import { GTDSidebar } from '@/components/GTDSidebar';
import { ProjectSidebar } from '@/components/ProjectSidebar';
import { HerdrSidebar } from '@/components/herdr/HerdrSidebar';
import { isAgentsPath } from '@/lib/herdr/hooks';
import { PhoneDrawerShell } from '@/components/phone/PhoneDrawerShell';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { useReveal } from '@/contexts/useRevealContext';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { useSettings } from '@/hooks';
import { cn } from '@/lib/utils';
import { SnowAccumulation } from '@/components/ChristmasEffects';
import { UI_FONT_SIZE_DEFAULT } from '@/lib/ui-appearance-defaults';
import { macWindowRadius } from '@/lib/windowCapture';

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
    const { collapsed, toggleCollapsed, width, setWidth, isResizing, setIsResizing, resetWidth } = useSidebarContext();
    const { sidebarVisible, fadeDuration, immediate } = useReveal();
    const { settings } = useSettings();
    // On phones the sidebar is a native-style overlay drawer, not a docked
    // rail: it slides over the content with a dimmed backdrop and never
    // squeezes the chat column. (Read from context at render time — a
    // module-level DOM check races the pre-paint platform assignment.)
    const { isIOS: IS_PHONE, isMac } = usePlatformContext();
    const { pathname } = useLocation();

    useEffect(() => {
        prewarmMoreMenuOnIdle();
    }, []);

    // Determine which sidebar to render based on settings
    const sidebarMode = settings?.ui?.sidebarMode ?? 'simple';
    // The side toggle's other side: the agents in herdr, on this computer or another.
    const SidebarComponent = isAgentsPath(pathname) ? HerdrSidebar : sidebarMode === 'gtd' ? GTDSidebar : sidebarMode === 'project' ? ProjectSidebar : Sidebar;

    if (IS_PHONE) {
        // Phone: a native-style overlay drawer (backdrop + slide + swipe
        // gestures) hosting the dedicated PhoneDrawer — never the desktop
        // Sidebar card, which is a workspace surface, not a nav drawer.
        return <PhoneDrawerShell open={!collapsed} onToggle={toggleCollapsed} />;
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
                // corners to the window radius (--window-radius, as Layout's
                // shell); the negative right inset leaves room for the
                // card's overhang, its shadow, and the snow overlay.
                clipPath: isMac ? 'inset(0 -60px 0 0 round var(--window-radius) 0 0 var(--window-radius))' : undefined,
            }}
        >
            <SidebarComponent
                collapsed={collapsed}
                onToggle={toggleCollapsed}
                width={width}
                onWidthChange={setWidth}
                onResizingChange={setIsResizing}
                onResetWidth={resetWidth}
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
                        // Track the sidebar card's --window-card-radius corner
                        // (window radius − m-2.5 gutter in px, at least 6).
                        borderRadius={Math.max(macWindowRadius() - 0.625 * (settings?.ui?.fontSize ?? UI_FONT_SIZE_DEFAULT), 6)}
                        heightScale={0.55}
                        showSparkles={false}
                    />
                </div>
            )}
        </div>
    );
});
