// The phone drawer's chrome: backdrop + sliding panel + the two gestures a
// native drawer is expected to have (edge-swipe to open, drag/swipe to
// close). The panel follows the finger with a direct style write — no React
// state per frame — and only commits open/closed at release.

import { memo, useCallback, useEffect, useRef } from 'react';
import { createPortal } from 'react-dom';
import { cn } from '@/lib/utils';
import { PhoneDrawer } from './PhoneDrawer';

interface PhoneDrawerShellProps {
    open: boolean;
    onToggle: () => void;
}

const EDGE_PX = 22;
const DECIDE_PX = 8;
const EASE = 'cubic-bezier(0.32, 0.72, 0, 1)';
const OPEN_MS = 340;

function drawerWidth(): number {
    return Math.min(320, Math.round((typeof window !== 'undefined' ? window.innerWidth : 375) * 0.85));
}

export const PhoneDrawerShell = memo(function PhoneDrawerShell({ open, onToggle }: PhoneDrawerShellProps) {
    const panelRef = useRef<HTMLDivElement>(null);
    const backdropRef = useRef<HTMLDivElement>(null);
    const openRef = useRef(open);
    openRef.current = open;
    const width = drawerWidth();

    // Gesture bookkeeping lives in a ref: touchmove must never re-render.
    const g = useRef<{
        active: boolean;
        decided: 'h' | 'v' | null;
        startX: number;
        startY: number;
        startT: number;
        lastX: number;
        lastT: number;
        fromOpen: boolean;
    } | null>(null);

    const paint = useCallback(
        (openness: number, animate: boolean) => {
            const panel = panelRef.current;
            const backdrop = backdropRef.current;
            if (!panel || !backdrop) return;
            const clamped = Math.max(0, Math.min(1, openness));
            panel.style.transition = animate ? `transform ${OPEN_MS}ms ${EASE}` : 'none';
            panel.style.transform = `translateX(${-(1 - clamped) * (width + 4)}px)`;
            panel.style.boxShadow = clamped > 0.02 ? '4px 0 28px rgba(0,0,0,0.28)' : 'none';
            backdrop.style.transition = animate ? `opacity ${OPEN_MS}ms ease` : 'none';
            backdrop.style.opacity = String(clamped);
        },
        [width]
    );

    // Commit the resting state whenever `open` flips (button, navigation,
    // gesture release) — always animated.
    useEffect(() => {
        paint(open ? 1 : 0, true);
    }, [open, paint]);

    useEffect(() => {
        const onMove = (e: TouchEvent) => {
            const s = g.current;
            if (!s?.active) return;
            const t = e.touches[0];
            if (!t) return;
            const dx = t.clientX - s.startX;
            const dy = t.clientY - s.startY;
            if (!s.decided) {
                if (Math.abs(dx) < DECIDE_PX && Math.abs(dy) < DECIDE_PX) return;
                s.decided = Math.abs(dx) > Math.abs(dy) * 1.2 ? 'h' : 'v';
                if (s.decided === 'v') {
                    s.active = false;
                    return;
                }
            }
            e.preventDefault();
            s.lastX = t.clientX;
            s.lastT = e.timeStamp;
            const openness = s.fromOpen ? 1 + dx / width : dx / width;
            paint(openness, false);
        };
        const onEnd = (e: TouchEvent) => {
            const s = g.current;
            g.current = null;
            document.removeEventListener('touchmove', onMove);
            document.removeEventListener('touchend', onEnd);
            document.removeEventListener('touchcancel', onEnd);
            if (!s || !s.active || s.decided !== 'h') return;
            const dx = s.lastX - s.startX;
            const dt = Math.max(1, e.timeStamp - s.lastT);
            const vx = (s.lastX - s.startX) / Math.max(1, e.timeStamp - s.startT); // px/ms overall
            const flick = Math.abs(dx) > 12 && dt < 120;
            const openness = s.fromOpen ? 1 + dx / width : dx / width;
            const shouldOpen = flick ? vx > 0 : openness > 0.5;
            if (shouldOpen !== openRef.current) {
                window.haptics?.tick?.('weak');
                onToggle(); // effect above animates to the new rest state
            } else {
                paint(shouldOpen ? 1 : 0, true);
            }
        };
        const onStart = (e: TouchEvent) => {
            const t = e.touches[0];
            if (!t || e.touches.length > 1) return;
            const isOpen = openRef.current;
            if (!isOpen) {
                if (t.clientX > EDGE_PX) return;
            } else {
                // Only a drag that begins on the drawer or its backdrop closes it.
                const target = e.target as Node | null;
                const insidePanel = panelRef.current?.contains(target ?? null);
                const onBackdrop = target === backdropRef.current;
                if (!insidePanel && !onBackdrop) return;
            }
            g.current = {
                active: true,
                decided: null,
                startX: t.clientX,
                startY: t.clientY,
                startT: e.timeStamp,
                lastX: t.clientX,
                lastT: e.timeStamp,
                fromOpen: isOpen,
            };
            document.addEventListener('touchmove', onMove, { passive: false });
            document.addEventListener('touchend', onEnd);
            document.addEventListener('touchcancel', onEnd);
        };
        document.addEventListener('touchstart', onStart, { passive: true });
        return () => {
            document.removeEventListener('touchstart', onStart);
            document.removeEventListener('touchmove', onMove);
            document.removeEventListener('touchend', onEnd);
            document.removeEventListener('touchcancel', onEnd);
        };
    }, [onToggle, paint, width]);

    return createPortal(
        <>
            <div
                ref={backdropRef}
                className={cn('fixed inset-0 z-[200] bg-black/40', !open && 'pointer-events-none')}
                style={{ opacity: 0 }}
                onClick={onToggle}
            />
            <div
                ref={panelRef}
                data-ios-drawer
                className="fixed left-0 top-0 z-[201] h-full overflow-hidden bg-background dark:bg-sidebar"
                style={{
                    paddingTop: 'env(safe-area-inset-top)',
                    width,
                    transform: `translateX(${-(width + 4)}px)`,
                    willChange: 'transform',
                    pointerEvents: open ? 'auto' : 'none',
                }}
                aria-hidden={!open}
            >
                <PhoneDrawer onClose={onToggle} />
            </div>
        </>,
        document.body
    );
});
