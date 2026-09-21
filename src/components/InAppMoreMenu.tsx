import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { cn } from '@/lib/utils';
import { MoreMenuContent } from '@/components/MoreMenuContent';

const GAP = 6;
const EDGE_PAD = 8;
const BUBBLE_BOX_SHADOW = '0 3px 10px rgba(0, 0, 0, 0.32), 0 1px 3px rgba(0, 0, 0, 0.2)';
const ARROW_HEIGHT = 8;
const ARROW_WIDTH = 16;

interface ShowPayload {
    clientRect: { x: number; y: number; width: number; height: number };
    showExternalThreads: boolean;
}

/**
 * In-app host for the sidebar "more" menu, used where the separate popover
 * BrowserWindow can't be positioned (Linux — Wayland compositors ignore
 * absolute top-level window placement, so that window lands at screen
 * center). The main process routes `more-menu:open` back to this window via
 * `onShowInApp` and the menu renders as a plain in-DOM popover anchored to
 * the trigger button. Close scheduling stays in the main process so the
 * hover open/close timing matches the separate-window implementation.
 */
export function InAppMoreMenuHost() {
    const bubbleRef = useRef<HTMLDivElement>(null);
    const [anchor, setAnchor] = useState<ShowPayload | null>(null);
    const [visible, setVisible] = useState(false);
    const [showExternalThreads, setShowExternalThreads] = useState(false);
    const [bubbleSize, setBubbleSize] = useState<{ width: number; height: number } | null>(null);

    useEffect(() => {
        if (!window.moreMenu?.onShowInApp) return;
        const offShow = window.moreMenu.onShowInApp(payload => {
            setAnchor(payload);
            setShowExternalThreads(!!payload.showExternalThreads);
            setVisible(true);
        });
        const offHide = window.moreMenu.onHideInApp(() => setVisible(false));
        return () => {
            offShow();
            offHide();
        };
    }, []);

    useEffect(() => {
        if (!visible) return;
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') window.moreMenu.close();
        };
        const onPointerDown = (e: PointerEvent) => {
            const bubble = bubbleRef.current;
            if (bubble && e.target instanceof Node && bubble.contains(e.target)) return;
            // Clicks on the trigger button are handled by its own open/close
            // logic — closing here too would make the menu flicker.
            if (anchor) {
                const r = anchor.clientRect;
                if (e.clientX >= r.x && e.clientX <= r.x + r.width && e.clientY >= r.y && e.clientY <= r.y + r.height) return;
            }
            window.moreMenu.close();
        };
        window.addEventListener('keydown', onKey);
        window.addEventListener('pointerdown', onPointerDown, true);
        return () => {
            window.removeEventListener('keydown', onKey);
            window.removeEventListener('pointerdown', onPointerDown, true);
        };
    }, [visible, anchor]);

    useLayoutEffect(() => {
        const el = bubbleRef.current;
        if (!el || !anchor) return;
        const measure = () => {
            const r = el.getBoundingClientRect();
            setBubbleSize({ width: Math.ceil(r.width), height: Math.ceil(r.height) });
        };
        measure();
        const ro = new ResizeObserver(measure);
        ro.observe(el);
        return () => ro.disconnect();
    }, [anchor]);

    if (!anchor) return null;

    const rect = anchor.clientRect;
    const triggerCenterX = rect.x + rect.width / 2;
    const width = bubbleSize?.width ?? 0;
    const height = bubbleSize?.height ?? 0;
    const left = Math.max(EDGE_PAD, Math.min(triggerCenterX - width / 2, window.innerWidth - width - EDGE_PAD));
    const top = Math.max(EDGE_PAD, rect.y - GAP - (ARROW_HEIGHT - 1) - height);
    const arrowLeft = Math.max(EDGE_PAD, Math.min(triggerCenterX - left - ARROW_WIDTH / 2, width - ARROW_WIDTH - EDGE_PAD));

    return createPortal(
        // data-capture-hide: Window Capture is launched from this very menu.
        // Its close is an IPC round trip plus a 150ms fade, while the capture
        // waits two frames — on Windows/Linux the still-opaque menu ended up in
        // the shot (Discord report). The capturing class hides it outright.
        <div
            data-capture-hide=""
            className={cn(
                'fixed select-none transition-all duration-150 ease-out',
                visible ? 'opacity-100 translate-y-0' : 'pointer-events-none opacity-0 -translate-y-1'
            )}
            style={{ left, top, zIndex: 10000, visibility: bubbleSize ? undefined : 'hidden' }}
            onMouseEnter={() => window.moreMenu.cancelClose()}
            onMouseLeave={() => window.moreMenu.scheduleClose()}
        >
            <div
                ref={bubbleRef}
                className="more-menu-bubble relative bg-popover text-popover-foreground border border-border/60 rounded-lg p-1 pb-2 flex flex-col gap-1"
                style={{ minWidth: 200, maxWidth: 260, boxShadow: BUBBLE_BOX_SHADOW }}
            >
                <MoreMenuContent
                    showExternalThreads={showExternalThreads}
                    onToggleExternalThreads={setShowExternalThreads}
                    onClose={() => window.moreMenu.close()}
                />

                <svg
                    aria-hidden
                    width={ARROW_WIDTH}
                    height={ARROW_HEIGHT}
                    viewBox={`0 0 ${ARROW_WIDTH} ${ARROW_HEIGHT}`}
                    className="absolute"
                    style={{
                        left: arrowLeft,
                        bottom: -ARROW_HEIGHT + 1,
                        filter: 'drop-shadow(0 1px 0 var(--border))',
                    }}
                >
                    <path d={`M0 0 L${ARROW_WIDTH / 2} ${ARROW_HEIGHT} L${ARROW_WIDTH} 0 Z`} fill="var(--popover)" />
                </svg>
            </div>
        </div>,
        document.body
    );
}
